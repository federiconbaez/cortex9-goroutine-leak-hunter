package domain

import "strings"

// NormalizeFunc quita los argumentos, la numeración de closures (`func1`,
// `func2.3`, `gowrap1`) y los sufijos de instanciación de genéricos.
func NormalizeFunc(f string) string {
	s := strings.TrimSpace(f)
	s = stripArgs(s)
	s = strings.ReplaceAll(s, "[...]", "")
	base := strings.LastIndex(s, "/") + 1
	parts := splitTopLevel(s[base:])
	out := parts[:0]
	for _, p := range parts {
		switch {
		case numbered(p, "func"):
			out = append(out, "funcN")
		case numbered(p, "gowrap"):
			out = append(out, "gowrapN")
		case isDigits(p) && len(out) > 0 && out[len(out)-1] == "funcN":
			// `func2.3`: closure dentro de closure, ya contada.
		default:
			out = append(out, p)
		}
	}
	return s[:base] + strings.Join(out, ".")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func numbered(s, prefix string) bool {
	return strings.HasPrefix(s, prefix) && isDigits(s[len(prefix):])
}

// stripArgs quita el grupo final de argumentos: `pkg.(*T).m(0xc0001, {…})`.
func stripArgs(s string) string {
	if !strings.HasSuffix(s, ")") {
		return s
	}
	depth := 0
	// El índice 0 no se mira: un `(` ahí dejaría el nombre vacío.
	for i := len(s) - 1; i > 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				head := s[:i]
				if strings.HasSuffix(head, ".") {
					return s
				}
				return head
			}
		}
	}
	return s
}

// splitTopLevel separa por `.` fuera de paréntesis y corchetes.
func splitTopLevel(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case '.':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// IsRuntime dice si una función (ya normalizada) es del runtime o de la
// librería estándar, es decir, no es código de la aplicación.
func IsRuntime(f string) bool {
	if f == "main" || strings.HasPrefix(f, "main.") {
		return false
	}
	base := strings.LastIndex(f, "/") + 1
	last, _, _ := strings.Cut(f[base:], ".")
	pkg := f[:base] + last
	first, _, _ := strings.Cut(pkg, "/")
	// La librería estándar no tiene un dominio en el primer segmento.
	return !strings.Contains(first, ".")
}

// blocking traduce la primitiva del runtime a la operación en la que la
// goroutine está bloqueada (para debug=1, que no trae estado).
var blocking = []struct{ prefix, op string }{
	{"runtime.chanrecv", "chan receive"},
	{"runtime.chansend", "chan send"},
	{"runtime.selectgo", "select"},
	{"runtime.block", "select (no cases)"},
	{"sync.runtime_SemacquireMutex", "sync.Mutex.Lock"},
	{"sync.runtime_SemacquireRWMutex", "sync.RWMutex.Lock"},
	{"sync.runtime_Semacquire", "semacquire"},
	{"sync.runtime_notifyListWait", "sync.Cond.Wait"},
	{"internal/poll.runtime_pollWait", "IO wait"},
	{"time.Sleep", "sleep"},
}

// State normaliza el estado del encabezado (`chan receive, 3 minutes` →
// `chan receive`). Sin estado, lo deduce de los frames del runtime.
func State(r Record) string {
	if s := strings.TrimSpace(r.State); s != "" {
		s, _, _ = strings.Cut(s, ",")
		s, _, _ = strings.Cut(s, " (")
		return strings.TrimSpace(s)
	}
	for _, f := range r.Frames {
		n := NormalizeFunc(f.Func)
		for _, b := range blocking {
			if strings.HasPrefix(n, b.prefix) {
				return b.op
			}
		}
	}
	return "unknown"
}

// Signature es la firma de un grupo de goroutines: operación, los primeros
// topK frames de la aplicación y quién la creó. Si no hay frames de la
// aplicación se usan los del runtime.
func Signature(r Record, topK int) string {
	var app, all []string
	for _, f := range r.Frames {
		n := NormalizeFunc(f.Func)
		if len(all) == 0 || all[len(all)-1] != n {
			all = append(all, n)
		}
		if !IsRuntime(n) && (len(app) == 0 || app[len(app)-1] != n) {
			app = append(app, n)
		}
	}
	frames := app
	if len(frames) == 0 {
		frames = all
	}
	frames = frames[:min(topK, len(frames))]
	sig := State(r) + " | " + strings.Join(frames, " < ")
	if r.CreatedBy != "" {
		sig += " | creada por " + NormalizeFunc(r.CreatedBy)
	}
	return sig
}
