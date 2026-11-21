package sandboxes

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const sniffBytes = 512

// ReadTextPage consumes bounded lines from r and returns a one-based continuation offset.
// Binary/image content is rejected. Long lines are consumed but only their prefix is returned.
func ReadTextPage(r io.Reader, offset, limit int) (FilePage, error) {
	offset = max(offset, 1)
	if limit <= 0 {
		limit = MaxPageLines
	}
	limit = min(limit, MaxPageLines)
	reader := bufio.NewReaderSize(r, MaxLineBytes+1)
	head, err := reader.Peek(sniffBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return FilePage{}, err
	}
	if len(head) > 0 && !strings.HasPrefix(http.DetectContentType(head), "text/") {
		return FilePage{}, fmt.Errorf("only text file reads are supported")
	}
	result := FilePage{}
	var out strings.Builder
	for number := 1; ; number++ {
		line, cut, err := readBoundedLine(reader)
		if errors.Is(err, io.EOF) {
			result.Text = out.String()
			return result, nil
		}
		if err != nil {
			return FilePage{}, err
		}
		if number < offset {
			continue
		}
		value := fmt.Sprintf("%d\t%s", number, strings.ToValidUTF8(string(line), "?"))
		if cut {
			value += " [line cut]"
		}
		value += "\n"
		if number >= offset+limit || out.Len()+len(value) > MaxPageBytes {
			result.Text = out.String()
			result.NextOffset = number
			return result, nil
		}
		out.WriteString(value)
	}
}
func readBoundedLine(r *bufio.Reader) ([]byte, bool, error) {
	line, more, err := r.ReadLine()
	if err != nil {
		return nil, false, err
	}
	cut := more || len(line) > MaxLineBytes
	line = append([]byte(nil), line[:min(len(line), MaxLineBytes)]...)
	for more {
		_, more, err = r.ReadLine()
		if err != nil {
			return nil, false, err
		}
	}
	return line, cut, nil
}
