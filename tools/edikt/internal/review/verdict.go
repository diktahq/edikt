// Package review computes immutable review inputs and validates reviewer output.
package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Limits are byte counts, checked before removing control characters.
const (
	MaxSummaryBytes     = 4096
	MaxReasonBytes      = 4096
	MaxFindingTextBytes = 8192
	MaxIdentifierBytes  = 256
	MaxPathBytes        = 4096
)

type Verdict struct {
	RunID                  string       `json:"run_id"`
	Status                 string       `json:"status"`
	Reason                 *string      `json:"reason"`
	PartsRead              []string     `json:"parts_read"`
	RecordsOpenedFromIndex []string     `json:"records_opened_from_index"`
	Findings               []Finding    `json:"findings"`
	Resolutions            []Resolution `json:"resolutions"`
	Summary                string       `json:"summary"`
}
type Finding struct {
	Record   string   `json:"record"`
	Sentence string   `json:"sentence"`
	Class    string   `json:"class"`
	Where    Location `json:"where"`
	Problem  string   `json:"problem"`
	Fix      string   `json:"fix"`
}
type Location struct {
	File      string `json:"file"`
	LineRange string `json:"line_range"`
}
type Resolution struct {
	FindingID string `json:"finding_id"`
	State     string `json:"state"`
}

var (
	sentencePattern = regexp.MustCompile(`^S[0-9]+$`)
	recordPattern   = regexp.MustCompile(`^((ADR|INV|GL)-[A-Za-z0-9-]+|[a-z0-9]+(-[a-z0-9]+)*)$`)
	linePattern     = regexp.MustCompile(`^[0-9]+(-[0-9]+)?$`)
)

func rejected(reason string) Verdict {
	return Verdict{Status: "not_reviewed", Reason: &reason, PartsRead: []string{}, RecordsOpenedFromIndex: []string{}, Findings: []Finding{}, Resolutions: []Resolution{}}
}

// DecodeVerdict never returns a usable partial verdict on a decoding failure.
// Delivery and run-id binding are checked by the recorder against issued inputs.
func DecodeVerdict(data []byte) Verdict {
	var v Verdict
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return rejected("JSON schema: " + err.Error())
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return rejected("JSON: expected exactly one object")
	}
	if err := requiredFields(data, reflect.TypeOf(v), "verdict"); err != nil {
		return rejected(err.Error())
	}
	if err := sanitize(reflect.ValueOf(&v).Elem(), "verdict"); err != nil {
		return rejected(err.Error())
	}
	if strings.TrimSpace(v.RunID) == "" {
		return rejected("run_id: must be non-empty")
	}
	switch v.Status {
	case "clean":
		if len(v.Findings) != 0 {
			return rejected("clean: findings must be empty")
		}
		if len(v.PartsRead) == 0 {
			return rejected("parts_read: clean requires something handed")
		}
	case "findings":
		if len(v.Findings) == 0 {
			return rejected("findings: at least one finding required")
		}
	case "not_reviewed":
		if v.Reason == nil || strings.TrimSpace(*v.Reason) == "" {
			return rejected("reason: not_reviewed requires a non-empty reason")
		}
		if len(v.Findings) != 0 {
			return rejected("not_reviewed: findings must be empty")
		}
	default:
		return rejected("status: invalid enum")
	}
	if v.Status != "not_reviewed" && v.Reason != nil {
		return rejected("reason: must be null unless not_reviewed")
	}
	for _, n := range v.PartsRead {
		if strings.TrimSpace(n) == "" {
			return rejected("parts_read: empty nonce")
		}
	}
	for _, r := range v.RecordsOpenedFromIndex {
		if !recordPattern.MatchString(r) {
			return rejected("records_opened_from_index: invalid record")
		}
	}
	for _, f := range v.Findings {
		if !recordPattern.MatchString(f.Record) {
			return rejected("record: invalid pattern")
		}
		if !sentencePattern.MatchString(f.Sentence) {
			return rejected("sentence: invalid pattern")
		}
		if f.Class != "violation" && f.Class != "reintroduces-retired" {
			return rejected("class: invalid enum")
		}
		if !linePattern.MatchString(f.Where.LineRange) {
			return rejected("line_range: invalid pattern")
		}
		start, end, span := strings.Cut(f.Where.LineRange, "-")
		a, err := strconv.ParseUint(start, 10, 64)
		if err != nil {
			return rejected("line_range: start overflows")
		}
		if span {
			b, err := strconv.ParseUint(end, 10, 64)
			if err != nil || a > b {
				return rejected("line_range: start must be <= end")
			}
		}
		if !validTreePath(f.Where.File) {
			return rejected("where.file: expected repo-relative path")
		}
	}
	for _, r := range v.Resolutions {
		if r.State != "fixed" && r.State != "persists" && r.State != "fix-removes-behaviour" {
			return rejected("state: invalid enum")
		}
	}
	return v
}

// The wire shape is checked separately from decoding: null and absence must not
// collapse into zero values, and JSON keys must match the schema's exact casing.
func requiredFields(data []byte, typ reflect.Type, path string) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("%s: null is not an object", path)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("%s: object required: %w", path, err)
	}
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		fields[f.Tag.Get("json")] = f.Type
	}
	for key := range obj {
		if _, ok := fields[key]; !ok {
			return fmt.Errorf("%s: unknown field %s", path, key)
		}
	}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		key := f.Tag.Get("json")
		raw, ok := obj[key]
		if !ok {
			return fmt.Errorf("%s.%s: required key absent", path, key)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if f.Type.Kind() == reflect.Pointer {
				continue
			}
			return fmt.Errorf("%s.%s: null is not allowed", path, key)
		}
		if f.Type.Kind() == reflect.Struct {
			if err := requiredFields(raw, f.Type, path+"."+key); err != nil {
				return err
			}
		}
		if f.Type.Kind() == reflect.Slice {
			var items []json.RawMessage
			if err := json.Unmarshal(raw, &items); err != nil {
				return fmt.Errorf("%s.%s: array required", path, key)
			}
			for _, item := range items {
				if bytes.Equal(bytes.TrimSpace(item), []byte("null")) {
					return fmt.Errorf("%s.%s: null item", path, key)
				}
				if f.Type.Elem().Kind() == reflect.Struct {
					if err := requiredFields(item, f.Type.Elem(), path+"."+key); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func sanitize(v reflect.Value, path string) error {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := sanitize(v.Field(i), path+"."+v.Type().Field(i).Tag.Get("json")); err != nil {
				return err
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if err := sanitize(v.Index(i), path); err != nil {
				return err
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			return sanitize(v.Elem(), path)
		}
	case reflect.String:
		s := v.String()
		cap := MaxIdentifierBytes
		switch {
		case strings.HasSuffix(path, ".summary"):
			cap = MaxSummaryBytes
		case strings.HasSuffix(path, ".reason"):
			cap = MaxReasonBytes
		case strings.HasSuffix(path, ".problem"), strings.HasSuffix(path, ".fix"):
			cap = MaxFindingTextBytes
		case strings.HasSuffix(path, ".file"):
			cap = MaxPathBytes
		}
		if len(s) > cap {
			return fmt.Errorf("%s: exceeds %d byte cap", path, cap)
		}
		if strings.Contains(s, "```") {
			return fmt.Errorf("%s: code fence forbidden", path)
		}
		s = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, s)
		if strings.Contains(s, "```") {
			return fmt.Errorf("%s: code fence forbidden", path)
		}
		v.SetString(s)
	}
	return nil
}
