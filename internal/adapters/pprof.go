// Package adapters implementa los puertos: parser de pprof, fuentes de
// snapshots, normalizador, detectores y reportes.
package adapters

import (
	"strconv"
	"strings"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// ParseProfile reconoce el formato debug=2 (bloques `goroutine N [estado]:`) o
// debug=1 (`N @ 0x…` con líneas `#`). Es total: lo que no entiende lo ignora.
func ParseProfile(text string) []domain.Record {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "goroutine profile: total") {
			return parseDebug1(lines)
		}
	}
	return parseDebug2(lines)
}

func goroutineHeader(l string) (state string, ok bool) {
	if !strings.HasPrefix(l, "goroutine ") || !strings.HasSuffix(l, "]:") {
		return "", false
	}
	open := strings.LastIndex(l, "[")
	if open == -1 {
		return "", false
	}
	return l[open+1 : len(l)-2], true
}

func parseDebug2(lines []string) []domain.Record {
	var out []domain.Record
	var cur *domain.Record
	flush := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], " ")
		if st, ok := goroutineHeader(l); ok {
			flush()
			cur = &domain.Record{Count: 1, State: st}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case l == "":
			flush()
		case strings.HasPrefix(l, "created by "):
			fn := strings.TrimPrefix(l, "created by ")
			fn, _, _ = strings.Cut(fn, " in goroutine ")
			cur.CreatedBy = fn
			if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\t") {
				i++
			}
		case strings.HasPrefix(l, "\t"):
			// Ubicación del último frame: `\t/app/x.go:12 +0x1d`.
			if n := len(cur.Frames); n > 0 {
				file, line := splitLocation(strings.TrimSpace(l))
				cur.Frames[n-1].File, cur.Frames[n-1].Line = file, line
			}
		case strings.HasPrefix(l, "..."):
			// `...additional frames elided...`
		default:
			cur.Frames = append(cur.Frames, domain.Frame{Func: l})
		}
	}
	flush()
	return out
}

func splitLocation(loc string) (string, int) {
	loc, _, _ = strings.Cut(loc, " +0x")
	i := strings.LastIndex(loc, ":")
	if i < 0 {
		return loc, 0
	}
	n, err := strconv.Atoi(loc[i+1:])
	if err != nil {
		return loc, 0
	}
	return loc[:i], n
}

func parseDebug1(lines []string) []domain.Record {
	var out []domain.Record
	var cur *domain.Record
	for _, l := range lines {
		if head, _, ok := strings.Cut(l, " @ "); ok && !strings.HasPrefix(l, "#") {
			if n, err := strconv.Atoi(strings.TrimSpace(head)); err == nil && n > 0 {
				if cur != nil {
					out = append(out, *cur)
				}
				cur = &domain.Record{Count: n}
				continue
			}
		}
		if cur == nil {
			continue
		}
		if !strings.HasPrefix(l, "#\t") {
			if strings.TrimSpace(l) == "" {
				out = append(out, *cur)
				cur = nil
			}
			continue
		}
		// `#\t0x6a4b11\tmain.worker+0x31\t/app/w.go:5`
		// Los campos van separados por uno o más tabs.
		f := strings.FieldsFunc(l, func(r rune) bool { return r == '\t' })
		if len(f) < 3 {
			continue
		}
		fn, _, _ := strings.Cut(f[2], "+0x")
		fr := domain.Frame{Func: fn}
		if len(f) > 3 {
			fr.File, fr.Line = splitLocation(f[3])
		}
		cur.Frames = append(cur.Frames, fr)
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}
