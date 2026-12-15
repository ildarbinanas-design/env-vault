package runner

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Build patterns only for mappings that were actually injected. Inherited
// variables (including absent optional mappings) never enter the matcher.
func maskPatterns(resolved ResolveResult) []pattern {
	targets := make(map[string]bool, len(resolved.Secrets))
	for _, s := range resolved.Secrets {
		targets[s.Env] = true
	}
	values := make(map[string]bool)
	for _, entry := range resolved.Env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !targets[key] || value == "" {
			continue
		}
		values[value] = true
		// Go builds a Windows UTF-16 environment by iterating over runes.
		// Also cover the child's replacement rune for each invalid byte.
		if runtime.GOOS == "windows" && !utf8.ValidString(value) {
			values[string([]rune(value))] = true
		}
	}
	// Keep original values distinct from their expansions. An encoding of
	// one value can itself be another injected value with its own encodings.
	seen := make(map[string]bool)
	var patterns []pattern
	for value := range values {
		for _, form := range representations(value) {
			if !seen[form] {
				seen[form] = true
				patterns = append(patterns, compilePattern(form))
			}
		}
	}
	return patterns
}

func representations(value string) []string {
	raw := []byte(value)
	forms := []string{value}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
		padded := enc.EncodeToString(raw)
		forms = append(forms, padded, strings.TrimRight(padded, "="))
	}
	lower := hex.EncodeToString(raw)
	for _, h := range []string{lower, strings.ToUpper(lower)} {
		forms = append(forms, h, "0x"+h, "0X"+h)
	}
	var full strings.Builder
	full.Grow(3 * len(raw))
	for i := 0; i < len(lower); i += 2 {
		full.WriteByte('%')
		full.WriteString(lower[i : i+2])
	}
	forms = append(forms, full.String(), strings.ToUpper(full.String()))
	for _, escaped := range []string{url.QueryEscape(value), url.PathEscape(value)} {
		// Change only escape digits. Lowercasing the entire string would
		// both miss a mixed-case token and mask unrelated text.
		alt := []byte(escaped)
		for i := 0; i+2 < len(alt); i++ {
			if alt[i] == '%' {
				for j := i + 1; j <= i+2; j++ {
					if alt[j] >= 'A' && alt[j] <= 'F' {
						alt[j] += 'a' - 'A'
					}
				}
				i += 2
			}
		}
		forms = append(forms, escaped, string(alt))
	}
	return forms
}
