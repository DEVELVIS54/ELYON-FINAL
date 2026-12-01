package clipboard

import (
	"encoding/binary"
	"strings"
)

// Noms des formats de presse-papiers Windows qui signalent un contenu sensible.
const (
	FormatExcludeFromMonitor = "ExcludeClipboardContentFromMonitorProcessing"
	FormatCanIncludeHistory  = "CanIncludeInClipboardHistory"
	FormatCanUploadToCloud   = "CanUploadToCloudClipboard"
	FormatViewerIgnore       = "Clipboard Viewer Ignore"
)

// Format decrit un format present dans le presse-papiers. Data doit contenir
// les octets du format quand il est lisible (au moins pour les drapeaux
// CanIncludeInClipboardHistory et CanUploadToCloudClipboard).
type Format struct {
	Name string
	Data []byte
}

// IsSensitive indique si le contenu vient d'un gestionnaire de mots de passe
// (ou d'une application qui demande de ne pas l'enregistrer). Un contenu
// sensible est ignore localement et n'est jamais transmis.
//
// Regles :
//   - ExcludeClipboardContentFromMonitorProcessing present : sensible ;
//   - Clipboard Viewer Ignore present (KeePass) : sensible ;
//   - CanIncludeInClipboardHistory ou CanUploadToCloudClipboard present avec
//     la valeur 0, ou avec une valeur illisible : sensible (par prudence).
func IsSensitive(formats []Format) bool {
	for _, f := range formats {
		switch {
		case strings.EqualFold(f.Name, FormatExcludeFromMonitor),
			strings.EqualFold(f.Name, FormatViewerIgnore):
			return true
		case strings.EqualFold(f.Name, FormatCanIncludeHistory),
			strings.EqualFold(f.Name, FormatCanUploadToCloud):
			if len(f.Data) < 4 || binary.LittleEndian.Uint32(f.Data[:4]) == 0 {
				return true
			}
		}
	}
	return false
}
