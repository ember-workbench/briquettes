package capture

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ember-workbench/briquettes/internal/events"
)

const (
	lineTempPattern = ".line-"
	// FramingBodyLimit bounds a framed output body before it is spilled to disk.
	FramingBodyLimit int64 = 64 << 20
)

// lineFramer retains original JSONL bytes including line endings. Large lines
// spill to disk; no Scanner token limit truncates provider output.
type lineFramer struct {
	directory    string
	buffer       bytes.Buffer
	file         *os.File
	size, offset int64
	broken       bool
	emit         func(io.Reader, int64, int64) error
	discard      func(error)
}

// Write frames complete output records, spilling oversized bodies without truncation.
func (f *lineFramer) Write(data []byte) error {
	var resultErr error
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		complete := end >= 0
		if !complete {
			end = len(data)
		} else {
			end++
		}
		chunk := data[:end]
		data = data[end:]
		if err := f.append(chunk); err != nil {
			resultErr = errors.Join(resultErr, err)
			if !f.broken && f.discard != nil {
				f.discard(err)
			}
			f.broken = true
		}
		f.size += int64(len(chunk))
		if complete {
			resultErr = errors.Join(resultErr, f.flush())
		}
	}
	return resultErr
}

func (f *lineFramer) append(data []byte) error {
	if f.broken {
		return nil
	}
	if f.size+int64(len(data)) > FramingBodyLimit {
		return fmt.Errorf("%w: provider frame exceeds framing limit", events.ErrTooLarge)
	}
	if f.file == nil && f.size+int64(len(data)) > events.InlineBodyLimit {
		file, err := os.CreateTemp(f.directory, lineTempPattern)
		if err != nil {
			return err
		}
		f.file = file
		if _, err := f.file.Write(f.buffer.Bytes()); err != nil {
			return err
		}
		f.buffer.Reset()
	}
	if f.file != nil {
		_, err := f.file.Write(data)
		return err
	}
	_, err := f.buffer.Write(data)
	return err
}

func (f *lineFramer) flush() (resultErr error) {
	defer func() {
		if f.file != nil {
			resultErr = errors.Join(resultErr, f.file.Close(), os.Remove(f.file.Name()))
			f.file = nil
		}
		f.offset += f.size
		f.size = 0
		f.buffer.Reset()
		f.broken = false
	}()
	if f.broken || f.size == 0 {
		return nil
	}
	var reader io.Reader = &f.buffer
	if f.file != nil {
		if _, err := f.file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		reader = f.file
	}
	return f.emit(reader, f.size, f.offset)
}
