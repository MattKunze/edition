package cli

import (
	"encoding/json"
	"fmt"
	"strings"
)

type flagKind int

const (
	flagBool flagKind = iota
	flagString
	flagInt
)

// flagDef describes one accepted flag. key is the internal storage key and
// token is the CLI spelling (for example "--url"). Global flags keep their
// short key; a command flag may intentionally reuse a global token such as
// --url in "feeds update" while using a distinct key.
type flagDef struct {
	key       string
	token     string
	kind      flagKind
	valueName string
	usage     string
}

var globalFlagDefs = []flagDef{
	{key: "url", token: "--url", kind: flagString, valueName: "URL", usage: "Edition server URL (default http://127.0.0.1:8080)"},
	{key: "token", token: "--token", kind: flagString, valueName: "TOKEN", usage: "Bearer API token"},
	{key: "config", token: "--config", kind: flagString, valueName: "PATH", usage: "Config file path (default ~/.config/edition/config.json)"},
	{key: "timeout", token: "--timeout", kind: flagString, valueName: "DURATION", usage: "HTTP timeout (default 30s)"},
	{key: "json", token: "--json", kind: flagBool, usage: "Force JSON output"},
	{key: "ndjson", token: "--ndjson", kind: flagBool, usage: "Emit one compact JSON object per line"},
	{key: "full", token: "--full", kind: flagBool, usage: "Include bulky HTML/body fields in structured output"},
	{key: "fields", token: "--fields", kind: flagString, valueName: "a,b,c", usage: "Project only these comma-separated fields"},
	{key: "help", token: "--help", kind: flagBool, usage: "Show help for this command"},
	{key: "help", token: "-h", kind: flagBool, usage: "Show help for this command"},
}

type parsedFlags struct {
	values      map[string]string
	bools       map[string]bool
	setKeys     map[string]bool
	positionals []string
}

func newParsedFlags() *parsedFlags {
	return &parsedFlags{
		values:      make(map[string]string),
		bools:       make(map[string]bool),
		setKeys:     make(map[string]bool),
		positionals: []string{},
	}
}

func (p *parsedFlags) set(key string) bool { return p.setKeys[key] }

func (p *parsedFlags) merge(other *parsedFlags) {
	if other == nil {
		return
	}
	p.positionals = append(p.positionals, other.positionals...)
	for key, value := range other.values {
		p.values[key] = value
		p.setKeys[key] = true
	}
	for key, value := range other.bools {
		p.bools[key] = value
		p.setKeys[key] = true
	}
}

// parseFlagArgs parses flags anywhere among positionals. It supports
// --flag value, --flag=value, boolean flags, -h, --help, and a bare -- to end
// flag parsing. A lone "-" is always a positional (stdin/opml marker).
func parseFlagArgs(args []string, defs []flagDef) (*parsedFlags, error) {
	byToken := make(map[string]flagDef, len(defs))
	for _, def := range defs {
		byToken[def.token] = def
	}
	out := newParsedFlags()
	endFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if endFlags {
			out.positionals = append(out.positionals, arg)
			continue
		}
		if arg == "--" {
			endFlags = true
			continue
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			out.positionals = append(out.positionals, arg)
			continue
		}
		token := arg
		inlineValue := ""
		hasInline := false
		if strings.HasPrefix(arg, "--") {
			if idx := strings.IndexByte(arg, '='); idx >= 0 {
				token = arg[:idx]
				inlineValue = arg[idx+1:]
				hasInline = true
			}
		}
		def, ok := byToken[token]
		if !ok {
			return nil, usageErrorf("unknown flag %s", token)
		}
		switch def.kind {
		case flagBool:
			value := true
			if hasInline {
				if err := json.Unmarshal([]byte(inlineValue), &value); err != nil {
					return nil, usageErrorf("invalid boolean for %s: %q", token, inlineValue)
				}
			}
			out.bools[def.key] = value
			out.setKeys[def.key] = true
		case flagString, flagInt:
			value := inlineValue
			if !hasInline {
				if i+1 >= len(args) {
					return nil, usageErrorf("flag %s requires a value", token)
				}
				i++
				value = args[i]
			}
			if def.kind == flagInt {
				var number int64
				if err := json.Unmarshal([]byte(strings.TrimSpace(value)), &number); err != nil {
					return nil, usageErrorf("invalid integer for %s: %q", token, value)
				}
				value = fmt.Sprintf("%d", number)
			}
			out.values[def.key] = value
			out.setKeys[def.key] = true
		}
	}
	return out, nil
}

// isGlobalFlagToken reports whether arg is a leading global flag, including a
// --flag=value spelling. It reports whether the flag consumes the next arg.
func isGlobalFlagToken(arg string) (bool, bool) {
	if arg == "-h" || arg == "--help" {
		return true, false
	}
	if !strings.HasPrefix(arg, "--") {
		return false, false
	}
	token := arg
	if idx := strings.IndexByte(arg, '='); idx >= 0 {
		token = arg[:idx]
	}
	for _, def := range globalFlagDefs {
		if def.token == token {
			if def.kind == flagBool {
				return true, false
			}
			return true, strings.IndexByte(arg, '=') < 0
		}
	}
	return false, false
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// globalFlags collects all parsed global options.
type globalFlags struct {
	URL     string
	Token   string
	Config  string
	Timeout string
	JSON    bool
	NDJSON  bool
	Full    bool
	Fields  []string
	Help    bool

	setKeys map[string]bool
}

func (g globalFlags) set(key string) bool {
	if g.setKeys == nil {
		return false
	}
	return g.setKeys[key]
}

func globalsFromParsed(parsed *parsedFlags) globalFlags {
	return globalFlags{
		URL:     parsed.values["url"],
		Token:   parsed.values["token"],
		Config:  parsed.values["config"],
		Timeout: parsed.values["timeout"],
		JSON:    parsed.bools["json"],
		NDJSON:  parsed.bools["ndjson"],
		Full:    parsed.bools["full"],
		Fields:  splitCSV(parsed.values["fields"]),
		Help:    parsed.bools["help"],
		setKeys: parsed.setKeys,
	}
}
