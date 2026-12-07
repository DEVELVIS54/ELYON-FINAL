//go:build !windows

package tray

// Tray n'existe que sous Windows ; ailleurs, Run renvoie ErrUnsupported.
type Tray struct{ cfg Config }

// New prepare l'icone.
func New(cfg Config) *Tray { return &Tray{cfg: cfg} }

// Run renvoie ErrUnsupported hors de Windows.
func (t *Tray) Run(ready func(error)) error {
	if ready != nil {
		ready(ErrUnsupported)
	}
	return ErrUnsupported
}

func (t *Tray) SetState(State)             {}
func (t *Tray) State() State               { return State{} }
func (t *Tray) Notify(title, text string)  {}
func (t *Tray) ShowQR(QRCode, int, string) {}
func (t *Tray) CloseQR()                   {}
func (t *Tray) Confirm(text string) bool   { return false }
func (t *Tray) Stop()                      {}

// OpenFile n'ouvre rien hors de Windows.
func (t *Tray) OpenFile(title string) (string, bool) { return "", false }
