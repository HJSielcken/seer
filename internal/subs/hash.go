package subs

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// Hash computes the OpenSubtitles movie hash: the file size plus the sum of
// the first and last 64 KiB read as little-endian uint64s.
func Hash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	const chunk = 64 << 10
	size := fi.Size()
	if size < chunk {
		return "", fmt.Errorf("file too small for hashing")
	}
	h := uint64(size)
	buf := make([]byte, chunk)
	for _, off := range []int64{0, size - chunk} {
		if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
			return "", err
		}
		for i := 0; i < chunk; i += 8 {
			h += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", h), nil
}
