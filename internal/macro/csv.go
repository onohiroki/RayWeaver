package macro

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func csvSingleRune(value, what string) (rune, error) {
	r := []rune(value)
	if len(r) != 1 {
		return 0, fmt.Errorf("%s must be a single character", what)
	}
	return r[0], nil
}

// parseCSV implements the CSV reading subset used by the Ruby shim. It
// supports single-rune delimiters and quote characters, LF/CRLF record
// separators, doubled-quote escaping, quoted fields containing line breaks,
// and optional blank-line skipping.
func parseCSV(text string, comma, quote rune, rowSep string, skipBlanks bool) ([][]string, error) {
	r := []rune(text)
	n := len(r)
	rows := [][]string{}
	i := 0
	for i < n {
		line := 1 + strings.Count(string(r[:i]), "\n")
		if advance, ok := matchRecordSep(r, i, rowSep); ok {
			if !skipBlanks {
				rows = append(rows, []string{})
			}
			i += advance
			continue
		}
		row := []string{}
		for {
			if i >= n {
				row = append(row, "")
				return append(rows, row), nil
			}
			field, next, term, err := parseCSVField(r, i, comma, quote, rowSep, line)
			if err != nil {
				return nil, err
			}
			row = append(row, field)
			i = next
			switch term {
			case csvTermComma:
				i++
				continue
			case csvTermRecord:
				rows = append(rows, row)
			case csvTermEOF:
				rows = append(rows, row)
				return rows, nil
			}
			break
		}
	}
	return rows, nil
}

const (
	csvTermEOF = iota
	csvTermComma
	csvTermRecord
)

func matchRecordSep(r []rune, i int, rowSep string) (int, bool) {
	n := len(r)
	if rowSep == "\r\n" {
		if i+1 < n && r[i] == '\r' && r[i+1] == '\n' {
			return 2, true
		}
		return 0, false
	}
	// Default LF accepts both LF and CRLF, as Go's encoding/csv does.
	if i+1 < n && r[i] == '\r' && r[i+1] == '\n' {
		return 2, true
	}
	if i < n && r[i] == '\n' {
		return 1, true
	}
	return 0, false
}

func parseCSVField(r []rune, start int, comma, quote rune, rowSep string, line int) (string, int, int, error) {
	n := len(r)
	i := start
	if i < n && r[i] == quote {
		i++
		var b strings.Builder
		for {
			if i >= n {
				return "", i, csvTermEOF, fmt.Errorf("malformed CSV: unclosed quoted field on line %d", line)
			}
			if r[i] == quote {
				if i+1 < n && r[i+1] == quote {
					b.WriteRune(quote)
					i += 2
					continue
				}
				i++
				break
			}
			b.WriteRune(r[i])
			i++
		}
		if i >= n {
			return b.String(), i, csvTermEOF, nil
		}
		if r[i] == comma {
			return b.String(), i, csvTermComma, nil
		}
		if advance, ok := matchRecordSep(r, i, rowSep); ok {
			return b.String(), i + advance, csvTermRecord, nil
		}
		return "", i, csvTermEOF, fmt.Errorf("malformed CSV: unexpected character after quoted field on line %d", line)
	}
	var b strings.Builder
	for i < n {
		if r[i] == comma {
			return b.String(), i, csvTermComma, nil
		}
		if advance, ok := matchRecordSep(r, i, rowSep); ok {
			return b.String(), i + advance, csvTermRecord, nil
		}
		if r[i] == quote {
			return "", i, csvTermEOF, fmt.Errorf("malformed CSV: bare quote in unquoted field on line %d", line)
		}
		b.WriteRune(r[i])
		i++
	}
	return b.String(), i, csvTermEOF, nil
}

// generateCSV writes rows with the configured delimiter, quote character and
// record separator. Quote doubling and field quoting follow encoding/csv's
// rules so existing Go-generated outputs remain stable.
func generateCSV(rows [][]string, comma, quote rune, rowSep string) (string, error) {
	var b strings.Builder
	for _, row := range rows {
		for j, field := range row {
			if j > 0 {
				b.WriteRune(comma)
			}
			if csvFieldNeedsQuotes(field, comma, quote) {
				b.WriteRune(quote)
				for _, ch := range field {
					if ch == quote {
						b.WriteRune(quote)
					}
					b.WriteRune(ch)
				}
				b.WriteRune(quote)
			} else {
				b.WriteString(field)
			}
		}
		b.WriteString(rowSep)
	}
	return b.String(), nil
}

func csvFieldNeedsQuotes(field string, comma, quote rune) bool {
	if field == "" {
		return false
	}
	if field == `\.` {
		return true
	}
	if strings.ContainsRune(field, comma) || strings.ContainsRune(field, quote) || strings.ContainsAny(field, "\r\n") {
		return true
	}
	r1, _ := utf8.DecodeRuneInString(field)
	return unicode.IsSpace(r1)
}
