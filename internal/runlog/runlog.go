// Package runlog turns Renovate's JSON log lines into readable ones.
package runlog

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

// Line is one log line. Fields keeps the order they were logged in.
type Line struct {
	Time   time.Time
	Level  int
	Msg    string
	Fields []Field
	raw    string
}

// Field is anything else logged with the message.
type Field struct {
	Key   string
	Value json.RawMessage
}

// The same on every line of a run, or noise.
var skipped = map[string]bool{
	"name": true, "hostname": true, "pid": true, "logContext": true, "v": true,
	"repository": true, "renovateVersion": true,
}

// Parse reads one line. Anything that isn't a JSON object becomes the
// message as it is.
func Parse(b []byte) Line {
	l := Line{raw: string(b)}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return Line{Msg: l.raw, raw: l.raw}
	}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		var value json.RawMessage
		if err != nil || !ok || dec.Decode(&value) != nil {
			return Line{Msg: l.raw, raw: l.raw}
		}
		switch key {
		case "time":
			_ = json.Unmarshal(value, &l.Time)
		case "level":
			_ = json.Unmarshal(value, &l.Level)
		case "msg":
			_ = json.Unmarshal(value, &l.Msg)
		default:
			if !skipped[key] {
				l.Fields = append(l.Fields, Field{key, value})
			}
		}
	}
	return l
}

// Finished reports whether this is Renovate's line for being done with the
// repo.
func (l Line) Finished() bool { return l.Msg == "Repository finished" }

// Format is "15:04:05  WARN  message  key=value", in local time.
func (l Line) Format(style term.Style) string {
	var parts []string
	if !l.Time.IsZero() {
		parts = append(parts, style.Dim(l.Time.Local().Format("15:04:05")))
	}
	msg := term.Clean(l.Msg)
	problem := l.Level >= operator.LevelWarn
	switch {
	case l.Level >= operator.LevelError:
		parts = append(parts, style.Red("ERROR "+msg))
	case problem:
		parts = append(parts, style.Yellow("WARN "+msg))
	default:
		parts = append(parts, msg)
	}
	var fields []string
	for _, f := range l.Fields {
		if text := f.format(problem); text != "" {
			fields = append(fields, term.Clean(f.Key)+"="+text)
		}
	}
	if len(fields) > 0 {
		parts = append(parts, style.Dim(strings.Join(fields, " ")))
	}
	return strings.Join(parts, "  ")
}

// maxNested bounds a nested value on a warning or error line.
const maxNested = 400

// format is empty for a value not worth showing. Nested values can run to
// many kilobytes (Renovate logs its whole report), so they show only on
// warnings and errors, and shortened.
func (f Field) format(problem bool) string {
	var v any
	if json.Unmarshal(f.Value, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		if f.Key == "commitSha" && len(v) > 7 {
			v = v[:7]
		}
		return quote(v)
	case map[string]any:
		if m, ok := v["message"].(string); ok && f.Key == "err" {
			return quote(m)
		}
		if len(v) == 0 {
			return ""
		}
	case []any:
		if len(v) == 0 {
			return ""
		}
	default:
		return string(f.Value)
	}
	if !problem {
		return ""
	}
	return term.Truncate(term.Clean(string(f.Value)), maxNested)
}

func quote(s string) string {
	s = term.Clean(s)
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, " =\"") || !utf8.ValidString(s) {
		return strconv.Quote(s)
	}
	return s
}
