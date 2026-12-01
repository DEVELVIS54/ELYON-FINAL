package clipboard

// MaxTextBytes borne la taille d'un texte transmis (1 Mio, comme l'historique).
const MaxTextBytes = 1 << 20

// Event est un changement du presse-papiers local, pret a etre traite :
// le texte est en UTF-8 et le HTML a deja ete assaini.
type Event struct {
	Text []byte // texte brut (peut etre vide)
	HTML []byte // fragment HTML assaini (peut etre vide)
	Seq  uint32 // numero de sequence Windows du presse-papiers
}

// Fingerprint renvoie l'empreinte qui identifie l'evenement pour l'anti-echo :
// celle du texte s'il y en a un, sinon celle du HTML.
func (e Event) Fingerprint() [32]byte {
	if len(e.Text) > 0 {
		return Fingerprint(e.Text)
	}
	return Fingerprint(e.HTML)
}

// Raw regroupe ce qui a ete lu dans le presse-papiers.
type Raw struct {
	Formats []Format // formats enregistres presents (avec les donnees des drapeaux)
	Text    []byte   // texte en UTF-8 (peut etre nil)
	CFHTML  []byte   // contenu brut du format "HTML Format" (peut etre nil)
}

// EventFromRaw transforme une lecture brute en evenement. Il renvoie false
// quand le contenu doit etre ignore : contenu sensible (gestionnaire de mots
// de passe), vide, ou trop volumineux. Le HTML est extrait puis assaini ; un
// HTML invalide est simplement ignore (le texte reste utilisable).
func EventFromRaw(r Raw) (Event, bool) {
	if IsSensitive(r.Formats) {
		return Event{}, false
	}
	var ev Event
	if text := NormalizeText(r.Text); len(text) > 0 && len(text) <= MaxTextBytes {
		ev.Text = text
	}
	if len(r.CFHTML) > 0 {
		if frag, err := ExtractCFHTMLFragment(r.CFHTML); err == nil {
			if safe, err := SanitizeHTML(frag); err == nil && len(safe) > 0 {
				ev.HTML = safe
			}
		}
	}
	if len(ev.Text) == 0 && len(ev.HTML) == 0 {
		return Event{}, false
	}
	return ev, true
}
