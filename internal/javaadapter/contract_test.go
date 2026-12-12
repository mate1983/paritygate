package javaadapter

import "testing"

func TestContractRejectsAmbiguousOrIncompleteResults(t *testing.T) {
	valid := `{"outcome":"return","value":{"type":"int","value":"1"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`
	if err := Validate([]byte(valid)); err != nil {
		t.Fatalf("valid result rejected: %v", err)
	}
	for name, data := range map[string]string{
		"duplicate key":        `{"outcome":"return","outcome":"throw","arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
		"null arguments":       `{"outcome":"return","value":{"type":"int","value":"1"},"arguments":null,"receiverState":"NONE","stdout":"","stderr":""}`,
		"missing result":       `{"outcome":"return","arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
		"empty receiver":       `{"outcome":"return","value":{"type":"void"},"arguments":[],"receiverState":{},"stdout":"","stderr":""}`,
		"invalid integer":      `{"outcome":"return","value":{"type":"int","value":"2147483648"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
		"odd utf16":            `{"outcome":"return","value":{"type":"string","utf16be":"YQ=="},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
		"bad float bits":       `{"outcome":"return","value":{"type":"float","bits":"NaN"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
		"noncanonical decimal": `{"outcome":"return","value":{"type":"BigDecimal","unscaled":"01","scale":"2"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := Validate([]byte(data)); err == nil {
				t.Fatal("invalid result accepted")
			}
		})
	}
}
