//go:build !windows

package store

// newDefaultProtector : la protection par DPAPI n'existe que sous Windows.
func newDefaultProtector() (Protector, error) {
	return nil, ErrUnsupported
}
