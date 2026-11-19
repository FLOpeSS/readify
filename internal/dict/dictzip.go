package dict

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

type dictzipReader struct {
	file *os.File

	randomAccess bool
	dataStart    int64
	chunkLen     int
	chunkSizes   []uint16

	mu       sync.Mutex
	cacheIdx int
	cache    []byte

	wholeOnce sync.Once
	whole     []byte
	wholeErr  error
}

func newDictzipReader(f *os.File) (*dictzipReader, error) {
	d := &dictzipReader{file: f, cacheIdx: -1}

	var header [10]byte
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return nil, fmt.Errorf("dictzip: header: %w", err)
	}
	if header[0] != 0x1f || header[1] != 0x8b || header[2] != 8 {
		return nil, errors.New("dictzip: not a gzip file")
	}

	flags := header[3]
	pos := int64(10)
	var extra []byte

	if flags&0x04 != 0 {
		var size [2]byte
		if _, err := f.ReadAt(size[:], pos); err != nil {
			return nil, fmt.Errorf("dictzip: extra length: %w", err)
		}
		pos += 2
		n := int(binary.LittleEndian.Uint16(size[:]))
		extra = make([]byte, n)
		if _, err := f.ReadAt(extra, pos); err != nil {
			return nil, fmt.Errorf("dictzip: extra field: %w", err)
		}
		pos += int64(n)
	}

	for i := 0; i+4 <= len(extra); {
		id1, id2 := extra[i], extra[i+1]
		n := int(binary.LittleEndian.Uint16(extra[i+2:]))
		i += 4
		if n > len(extra)-i {
			break
		}
		if id1 == 'R' && id2 == 'A' {
			if err := d.parseRA(extra[i : i+n]); err != nil {
				return nil, err
			}
		}
		i += n
	}

	if flags&0x08 != 0 {
		var err error
		pos, err = skipZeroTerminated(f, pos)
		if err != nil {
			return nil, fmt.Errorf("dictzip: file name: %w", err)
		}
	}
	if flags&0x10 != 0 {
		var err error
		pos, err = skipZeroTerminated(f, pos)
		if err != nil {
			return nil, fmt.Errorf("dictzip: comment: %w", err)
		}
	}
	if flags&0x02 != 0 {
		pos += 2
	}

	d.dataStart = pos
	if d.randomAccess {
		var total int64
		for _, size := range d.chunkSizes {
			total += int64(size)
		}
		st, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if d.dataStart+total > st.Size() {
			return nil, errors.New("dictzip: truncated chunk table")
		}
	}

	return d, nil
}

func (d *dictzipReader) parseRA(content []byte) error {
	if len(content) < 6 {
		return errors.New("dictzip: short RA field")
	}
	chunkLen := int(binary.LittleEndian.Uint16(content[2:4]))
	chunkCount := int(binary.LittleEndian.Uint16(content[4:6]))
	if chunkLen <= 0 || chunkCount <= 0 {
		return errors.New("dictzip: invalid RA chunk table")
	}
	if len(content) < 6+2*chunkCount {
		return errors.New("dictzip: incomplete RA chunk table")
	}
	sizes := make([]uint16, chunkCount)
	for i := range sizes {
		sizes[i] = binary.LittleEndian.Uint16(content[6+2*i:])
	}
	d.randomAccess = true
	d.chunkLen = chunkLen
	d.chunkSizes = sizes
	return nil
}

func skipZeroTerminated(f *os.File, pos int64) (int64, error) {
	var one [1]byte
	for {
		if _, err := f.ReadAt(one[:], pos); err != nil {
			return pos, err
		}
		pos++
		if one[0] == 0 {
			return pos, nil
		}
	}
}

func (d *dictzipReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("dictzip: negative offset")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if !d.randomAccess {
		return d.readWholeAt(p, off)
	}

	n := 0
	for n < len(p) {
		index := int(off / int64(d.chunkLen))
		if index >= len(d.chunkSizes) {
			if n == 0 {
				return 0, io.EOF
			}
			return n, io.EOF
		}
		within := int(off % int64(d.chunkLen))
		chunk, err := d.chunk(index)
		if err != nil {
			if n > 0 {
				return n, err
			}
			return 0, err
		}
		if within >= len(chunk) {
			if n == 0 {
				return 0, io.EOF
			}
			return n, io.EOF
		}
		copied := copy(p[n:], chunk[within:])
		n += copied
		off += int64(copied)
	}
	return n, nil
}

func (d *dictzipReader) chunk(index int) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.cacheIdx == index && d.cache != nil {
		return d.cache, nil
	}

	start := d.dataStart
	for i := 0; i < index; i++ {
		start += int64(d.chunkSizes[i])
	}
	size := int64(d.chunkSizes[index])
	if size == 0 {
		d.cacheIdx, d.cache = index, []byte{}
		return d.cache, nil
	}

	compressed := make([]byte, size)
	if _, err := d.file.ReadAt(compressed, start); err != nil {
		return nil, fmt.Errorf("dictzip: chunk %d: %w", index, err)
	}

	zr := flate.NewReader(bytes.NewReader(compressed))
	data, err := io.ReadAll(zr)
	zr.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("dictzip: chunk %d: %w", index, err)
	}
	if len(data) == 0 && err != nil {
		return nil, fmt.Errorf("dictzip: chunk %d: %w", index, err)
	}

	d.cacheIdx, d.cache = index, data
	return data, nil
}

func (d *dictzipReader) readWholeAt(p []byte, off int64) (int, error) {
	d.wholeOnce.Do(func() {
		if _, err := d.file.Seek(0, io.SeekStart); err != nil {
			d.wholeErr = err
			return
		}
		zr, err := gzip.NewReader(d.file)
		if err != nil {
			d.wholeErr = err
			return
		}
		d.whole, d.wholeErr = io.ReadAll(zr)
		zr.Close()
	})
	if d.wholeErr != nil {
		return 0, d.wholeErr
	}
	if off >= int64(len(d.whole)) {
		return 0, io.EOF
	}
	n := copy(p, d.whole[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
