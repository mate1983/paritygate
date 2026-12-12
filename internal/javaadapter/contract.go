// Package javaadapter validates the bounded Java oracle output contract.
package javaadapter

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/mate1983/paritygate/internal/compare"
)

const Contract = "java-oracle-v1"

func object(raw json.RawMessage, required []string, optional ...string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, errors.New("expected object")
	}
	allowed := make(map[string]bool, len(required)+len(optional))
	for _, key := range required {
		allowed[key] = true
		if _, ok := obj[key]; !ok {
			return nil, errors.New("missing field")
		}
	}
	for _, key := range optional {
		allowed[key] = true
	}
	for key := range obj {
		if !allowed[key] {
			return nil, errors.New("unknown field")
		}
	}
	return obj, nil
}

func text(raw json.RawMessage) (string, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", errors.New("null string")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	return value, nil
}

func validateEncoded(raw json.RawMessage, utf16, single bool) error {
	s, err := text(raw)
	if err != nil {
		return err
	}
	data, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || (utf16 && len(data)%2 != 0) || (single && len(data) != 2) {
		return errors.New("invalid encoded value")
	}
	return nil
}

func validateValue(raw json.RawMessage, allowVoid bool) error {
	obj, err := object(raw, []string{"type"}, "value", "utf16be", "base64", "bits", "null", "unscaled", "scale", "epochMillis")
	if err != nil {
		return err
	}
	typeName, err := text(obj["type"])
	if err != nil {
		return err
	}
	if null, ok := obj["null"]; ok {
		if (typeName != "string" && typeName != "byte[]" && typeName != "BigDecimal" && typeName != "Date") || !bytes.Equal(bytes.TrimSpace(null), []byte("true")) || len(obj) != 2 {
			return errors.New("invalid null")
		}
		return nil
	}
	if typeName == "void" {
		if !allowVoid || len(obj) != 1 {
			return errors.New("invalid void")
		}
		return nil
	}
	if typeName == "BigDecimal" {
		unscaled, unscaledOK := obj["unscaled"]
		scale, scaleOK := obj["scale"]
		if !unscaledOK || !scaleOK || len(obj) != 3 {
			return errors.New("invalid decimal")
		}
		u, err := text(unscaled)
		if err != nil || !regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`).MatchString(u) {
			return errors.New("invalid decimal unscaled value")
		}
		s, err := text(scale)
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil || strconv.FormatInt(n, 10) != s {
			return errors.New("invalid decimal scale")
		}
		return nil
	}
	if len(obj) != 2 {
		return errors.New("invalid value fields")
	}
	switch typeName {
	case "string", "char":
		raw, ok := obj["utf16be"]
		if !ok {
			return errors.New("missing string")
		}
		return validateEncoded(raw, true, typeName == "char")
	case "byte[]":
		raw, ok := obj["base64"]
		if !ok {
			return errors.New("missing bytes")
		}
		return validateEncoded(raw, false, false)
	case "Date":
		raw, ok := obj["epochMillis"]
		if !ok {
			return errors.New("missing date")
		}
		s, err := text(raw)
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != s {
			return errors.New("invalid date")
		}
		return nil
	case "float", "double":
		raw, ok := obj["bits"]
		if !ok {
			return errors.New("missing float bits")
		}
		s, err := text(raw)
		if err != nil {
			return err
		}
		pattern := `^[0-9a-f]{8}$`
		if typeName == "double" {
			pattern = `^[0-9a-f]{16}$`
		}
		if !regexp.MustCompile(pattern).MatchString(s) {
			return errors.New("invalid float bits")
		}
		return nil
	case "boolean":
		raw, ok := obj["value"]
		if !ok {
			return errors.New("missing boolean")
		}
		s, err := text(raw)
		if err != nil || (s != "true" && s != "false") {
			return errors.New("invalid boolean")
		}
		return nil
	case "byte", "short", "int", "long":
		raw, ok := obj["value"]
		if !ok {
			return errors.New("missing integer")
		}
		s, err := text(raw)
		if err != nil {
			return err
		}
		bits := map[string]int{"byte": 8, "short": 16, "int": 32, "long": 64}[typeName]
		n, err := strconv.ParseInt(s, 10, bits)
		if err != nil || strconv.FormatInt(n, 10) != s {
			return errors.New("invalid integer")
		}
		return nil
	default:
		return errors.New("unsupported type")
	}
}

// Validate rejects missing, malformed or ambiguous adapter output. It does
// not establish that the adapter observed all business state or side effects.
func Validate(data []byte) error {
	if err := compare.ValidateJSON(data); err != nil {
		return err
	}
	obj, err := object(data, []string{"outcome", "arguments", "receiverState", "stdout", "stderr"}, "value", "exception")
	if err != nil {
		return err
	}
	outcome, err := text(obj["outcome"])
	if err != nil {
		return err
	}
	switch outcome {
	case "return":
		v, ok := obj["value"]
		if !ok || obj["exception"] != nil {
			return errors.New("invalid return")
		}
		if err := validateValue(v, true); err != nil {
			return err
		}
	case "throw":
		v, ok := obj["exception"]
		if !ok || obj["value"] != nil {
			return errors.New("invalid exception")
		}
		e, err := object(v, []string{"class", "messageUtf16be"})
		if err != nil {
			return err
		}
		name, err := text(e["class"])
		if err != nil || strings.TrimSpace(name) == "" {
			return errors.New("invalid exception class")
		}
		if !bytes.Equal(bytes.TrimSpace(e["messageUtf16be"]), []byte("null")) {
			if err := validateEncoded(e["messageUtf16be"], true, false); err != nil {
				return err
			}
		}
	default:
		return errors.New("invalid outcome")
	}
	var args []json.RawMessage
	if err := json.Unmarshal(obj["arguments"], &args); err != nil || args == nil {
		return errors.New("invalid arguments")
	}
	for _, arg := range args {
		if err := validateValue(arg, false); err != nil {
			return err
		}
	}
	if !bytes.Equal(bytes.TrimSpace(obj["receiverState"]), []byte(`"NONE"`)) {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(obj["receiverState"], &fields); err != nil || len(fields) == 0 {
			return errors.New("invalid receiver state")
		}
		for name, field := range fields {
			if name == "" {
				return errors.New("invalid receiver field")
			}
			if err := validateValue(field, false); err != nil {
				return err
			}
		}
	}
	if err := validateEncoded(obj["stdout"], false, false); err != nil {
		return err
	}
	return validateEncoded(obj["stderr"], false, false)
}
