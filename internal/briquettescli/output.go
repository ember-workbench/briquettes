package briquettescli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"unicode"
)

func writeOutput(out io.Writer, value any, asJSON bool) error {
	if asJSON {
		return writeJSON(out, value)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	var text strings.Builder
	object, ok := decoded.(map[string]any)
	if ok {
		if items, ok := object["items"].([]any); ok {
			if err := humanPage(&text, items); err != nil {
				return err
			}
			if cursor, ok := object["next_cursor"].(string); ok && cursor != "" {
				fmt.Fprintf(&text, "\nContinue with --cursor %s\n", safeText(cursor))
			}
		} else {
			humanValue(&text, decoded, "")
		}
	} else {
		humanValue(&text, decoded, "")
	}
	_, err = io.WriteString(out, text.String())
	return err
}

func humanPage(out *strings.Builder, items []any) error {
	if len(items) == 0 {
		out.WriteString("No items.\n")
		return nil
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		humanValue(out, items, "")
		return nil
	}
	type column struct{ key, title string }
	var columns []column
	switch {
	case first["execution_id"] != nil && first["payload"] == nil:
		columns = []column{{"execution_id", "EXECUTION"}, {"state", "STATE"}, {"repository", "REPOSITORY"}, {"workflow", "WORKFLOW"}}
	case first["template"] != nil:
		columns = []column{{"id", "WORKFLOW"}, {"template", "TEMPLATE"}, {"description", "DESCRIPTION"}}
	case first["base_branch"] != nil:
		columns = []column{{"id", "REPOSITORY"}, {"base_branch", "BASE BRANCH"}, {"url", "URL"}, {"workflows", "WORKFLOWS"}}
	default:
		for _, item := range items {
			humanValue(out, item, "")
			out.WriteByte('\n')
		}
		return nil
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	headers := make([]string, len(columns))
	for i, column := range columns {
		headers[i] = column.title
	}
	if _, err := fmt.Fprintln(table, strings.Join(headers, "\t")); err != nil {
		return err
	}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("API page contains a non-object item")
		}
		values := make([]string, len(columns))
		for i, column := range columns {
			values[i] = strings.Join(strings.Fields(displayValue(record[column.key])), " ")
		}
		if _, err := fmt.Fprintln(table, strings.Join(values, "\t")); err != nil {
			return err
		}
	}

	return table.Flush()
}

func humanValue(out *strings.Builder, value any, indent string) {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) == 0 {
			out.WriteString(indent + "(none)\n")
		}
		for _, key := range keys {
			switch child := typed[key].(type) {
			case map[string]any, []any:
				fmt.Fprintf(out, "%s%s:\n", indent, humanLabel(key))
				humanValue(out, child, indent+"  ")
			default:
				lines := strings.Split(displayValue(child), "\n")
				fmt.Fprintf(out, "%s%s: %s\n", indent, humanLabel(key), lines[0])
				for _, line := range lines[1:] {
					fmt.Fprintf(out, "%s  %s\n", indent, line)
				}
			}
		}
	case []any:
		if len(typed) == 0 {
			out.WriteString(indent + "(none)\n")
		}
		for _, item := range typed {
			switch item.(type) {
			case map[string]any, []any:
				out.WriteString(indent + "-\n")
				humanValue(out, item, indent+"  ")
			default:
				fmt.Fprintf(out, "%s- %s\n", indent, displayValue(item))
			}
		}
	default:
		fmt.Fprintf(out, "%s%s\n", indent, displayValue(value))
	}
}

func humanLabel(key string) string {
	words := strings.Split(key, "_")
	for i, word := range words {
		switch word {
		case "id", "url", "api", "ci":
			words[i] = strings.ToUpper(word)
		default:
			if word != "" {
				words[i] = strings.ToUpper(word[:1]) + word[1:]
			}
		}
	}
	return safeText(strings.Join(words, " "))
}
func displayValue(value any) string {
	if value == nil {
		return "—"
	}
	switch typed := value.(type) {
	case []any:
		var values []string
		for _, item := range typed {
			values = append(values, displayValue(item))
		}
		return strings.Join(values, ", ")
	case string:
		return safeText(typed)
	default:
		return safeText(fmt.Sprint(value))
	}
}
func safeText(text string) string {
	var safe strings.Builder
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' {
			fmt.Fprintf(&safe, "\\u%04x", r)
		} else {
			safe.WriteRune(r)
		}
	}
	return safe.String()
}
