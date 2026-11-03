package briquettescli

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"
)

//go:generate sh -c "go run ../../cmd/mr help --man > ../../docs/briquettes.1"

// writeMan renders the same command and API help used by --help, so the checked-in
// manual cannot develop its own copy of flag descriptions or API constraints.
func writeMan(out io.Writer) error {
	var man strings.Builder
	man.WriteString(".TH BRIQUETTES 1 \"November 3, 2026\" \"Briquettes\"\n.SH NAME\nbriquettes, mr \\- start and inspect workflow executions\n.SH OVERVIEW\n")
	manBlock(&man, rootHelp)
	commands := make([]string, 0, len(commandHelp))
	for command := range commandHelp {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	for _, command := range commands {
		fmt.Fprintf(&man, ".SS %s\n", command)
		api, err := apiHelp(command)
		if err != nil {
			return err
		}
		manBlock(&man, "Usage: mr "+command+" [options]\n\n"+commandHelp[command]+"\n\n"+api)
		var flagsText bytes.Buffer
		_, flags, err := commandFlags(command, &flagsText)
		if err != nil {
			return err
		}
		flags.Lookup("url").DefValue = defaultAPIServiceURL
		flags.PrintDefaults()
		manBlock(&man, "Options:\n"+flagsText.String())
	}
	_, err := io.WriteString(out, man.String())
	return err
}

const manualTextWidth = 78

func manBlock(out *strings.Builder, text string) {
	out.WriteString(".nf\n")
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		line = strings.ReplaceAll(line, "\t", "    ")
		if len(line) > manualTextWidth {
			var wrapped strings.Builder
			column := 0
			for _, word := range strings.Fields(line) {
				if column > 0 && column+1+len(word) > manualTextWidth {
					wrapped.WriteString("\n")
					column = 0
				}
				if column > 0 {
					wrapped.WriteByte(' ')
					column++
				}
				wrapped.WriteString(word)
				column += len(word)
			}
			line = wrapped.String()
		}
		line = strings.ReplaceAll(line, "\\", "\\e")
		if strings.HasPrefix(line, ".") || strings.HasPrefix(line, "'") {
			line = "\\&" + line
		}
		out.WriteString(line + "\n")
	}
	out.WriteString(".fi\n")
}
