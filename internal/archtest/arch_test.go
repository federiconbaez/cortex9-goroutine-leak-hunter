// Package archtest verifica la regla de dependencias de la arquitectura
// hexagonal: el dominio no conoce a nadie, los puertos solo al dominio y los
// adaptadores no conocen a la aplicación.
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/federiconbaez/cortex9-goroutine-leak-hunter"

// imports devuelve los imports (sin tests) de los paquetes bajo dir.
func imports(t *testing.T, dir string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			out[p] = append(out[p], path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatalf("no hay archivos en %s", dir)
	}
	return out
}

// stdlib que el dominio puede usar: nada de E/S, red, reloj ni runtime.
var domainAllowed = map[string]bool{
	"errors": true, "fmt": true, "math": true, "sort": true, "strings": true, "strconv": true, "slices": true,
}

func TestDomainIsPure(t *testing.T) {
	for file, ims := range imports(t, "../domain") {
		for _, im := range ims {
			if !domainAllowed[im] {
				t.Errorf("%s importa %s", file, im)
			}
		}
	}
}

func TestPortsOnlyKnowDomain(t *testing.T) {
	for file, ims := range imports(t, "../ports") {
		for _, im := range ims {
			if strings.HasPrefix(im, module) && im != module+"/internal/domain" {
				t.Errorf("%s importa %s", file, im)
			}
		}
	}
}

func TestAdaptersDoNotKnowApp(t *testing.T) {
	for file, ims := range imports(t, "../adapters") {
		for _, im := range ims {
			if strings.HasPrefix(im, module+"/internal/app") || strings.HasPrefix(im, module+"/cmd") {
				t.Errorf("%s importa %s", file, im)
			}
		}
	}
}

func TestCmdOnlyKnowsApp(t *testing.T) {
	for file, ims := range imports(t, "../../cmd") {
		for _, im := range ims {
			if strings.HasPrefix(im, module) && im != module+"/internal/app" {
				t.Errorf("%s importa %s", file, im)
			}
		}
	}
}
