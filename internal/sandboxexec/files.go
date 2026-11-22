package sandboxexec

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

// FormatRead returns a bounded readable page from the file-transfer stream.
// It owns neither the reader nor its lifetime; callers cancel the transfer when
// the page completes. Scanner buffers and captured output are bounded.
func FormatRead(ctx context.Context, in io.Reader, request ReadRequest) (string, error) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, MaxLineBytes)
	start := max(request.Offset, 1)
	limit := request.Limit
	if limit <= 0 {
		limit = DefaultReadLines
	}
	var out strings.Builder
	count := 0
	for number := 1; scanner.Scan(); number++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if number < start {
			continue
		}
		runes := []rune(strings.ToValidUTF8(scanner.Text(), "�"))
		line := string(runes[:min(len(runes), MaxLineRunes)])
		if len(runes) > MaxLineRunes {
			line += "..."
		}
		value := fmt.Sprintf("%6d|%s\n", number, line)
		if out.Len()+len(value) > MaxOutputBytes {
			fmt.Fprintf(&out, "[output truncated; continue with offset=%d]", number)
			return strings.TrimSuffix(out.String(), "\n"), nil
		}
		out.WriteString(value)
		count++
		if count == limit {
			if request.Limit <= 0 {
				fmt.Fprintf(&out, "[read limited to %d lines; continue with offset=%d]", limit, number+1)
			}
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
