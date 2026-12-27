package sandboxexec

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

const readContinuation = "[continue with offset=%d]"

// FormatRead returns a numbered page and includes the first unread offset when the page fills.
// The caller owns the reader and cancels the transfer when this function returns.
func FormatRead(ctx context.Context, in io.Reader, request ReadRequest) (string, error) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, MaxLineBytes)
	start := max(request.Offset, 1)
	limit := request.Limit
	if limit <= 0 {
		limit = DefaultReadLines
	}
	var out strings.Builder
	for number := 1; scanner.Scan(); number++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if number < start {
			continue
		}
		line := formatReadLine(number, scanner.Text())
		last := number-start+1 == limit
		// Reserve room for the continuation before adding a line.
		var next string
		if !last || request.Limit <= 0 {
			next = fmt.Sprintf(readContinuation, number+1)
		}
		if out.Len()+len(line)+len(next) > MaxReadPageBytes {
			fmt.Fprintf(&out, readContinuation, number)
			return out.String(), nil
		}
		out.WriteString(line)
		if last {
			out.WriteString(next)
			return strings.TrimSuffix(out.String(), "\n"), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read source file: %w", err)
	}
	if out.Len() == 0 {
		return "File is empty.", nil
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func formatReadLine(number int, source string) string {
	runes := []rune(strings.ToValidUTF8(source, "�"))
	if len(runes) > MaxLineRunes {
		return fmt.Sprintf("%6d|%s...\n", number, string(runes[:MaxLineRunes]))
	}
	return fmt.Sprintf("%6d|%s\n", number, string(runes))
}

// ApplyEdit validates exact matching and bounded replacement expansion before
// returning the new text. The caller owns reading and writing through kagent.
func ApplyEdit(content string, request EditRequest) (string, error) {
	if len(content) > MaxEditFileBytes {
		return "", fmt.Errorf("file exceeds edit size limit")
	}
	if request.OldString == "" {
		return "", fmt.Errorf("old_string cannot be empty")
	}
	if request.OldString == request.NewString {
		return "", fmt.Errorf("old_string and new_string must be different")
	}
	count := strings.Count(content, request.OldString)
	if count == 0 {
		return "", fmt.Errorf("old_string not found")
	}
	if count > 1 && !request.ReplaceAll {
		return "", fmt.Errorf("old_string appears %d times; provide more context or set replace_all=true", count)
	}
	if !request.ReplaceAll {
		count = 1
	}
	base := len(content) - count*len(request.OldString)
	if len(request.NewString) > 0 && count > (MaxEditFileBytes-base)/len(request.NewString) {
		return "", fmt.Errorf("replacement exceeds edit size limit")
	}
	return strings.Replace(content, request.OldString, request.NewString, count), nil
}
