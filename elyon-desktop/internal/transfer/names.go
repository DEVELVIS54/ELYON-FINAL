package transfer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SafeName rend un nom de fichier recu sans danger sous Windows : pas de
// chemin, pas de caractere interdit ou de controle, pas de nom reserve (CON,
// NUL, COM1...), pas de point ou d'espace final. Le resultat n'est jamais vide.
func SafeName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	name = strings.TrimLeft(name, ".")
	if name == "" {
		name = "fichier"
	}
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if reservedName(strings.TrimRight(base, " ")) {
		name = "_" + name
	}
	for len(name) > MaxNameBytes {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	return name
}

func reservedName(s string) bool {
	switch strings.ToUpper(s) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	u := strings.ToUpper(s)
	if len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) {
		c := u[3]
		return c >= '0' && c <= '9'
	}
	if len(u) == 5 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) {
		// COM¹, COM², COM³ en UTF-8 (2 octets)
		return strings.HasSuffix(u, "¹") || strings.HasSuffix(u, "²") || strings.HasSuffix(u, "³")
	}
	return false
}

// errNoFreeName est renvoyee quand 1000 noms sont deja pris.
var errNoFreeName = errors.New("transfer: aucun nom de fichier libre")

// moveToFree deplace tmp dans dir sous le nom name, ou "nom (1).ext",
// "nom (2).ext"... si le nom est pris. Un fichier existant n'est jamais ecrase.
func moveToFree(tmp, dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		n := name
		if i > 0 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		dst := filepath.Join(dir, n)
		// Reserver le nom avec O_EXCL evite d'ecraser un fichier cree entre-temps.
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		f.Close()
		if err := os.Rename(tmp, dst); err != nil {
			os.Remove(dst)
			return "", err
		}
		return dst, nil
	}
	return "", errNoFreeName
}
