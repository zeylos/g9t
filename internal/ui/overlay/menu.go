package overlay

type MenuItem struct{ Key, Desc, ID string }

type Menu struct {
	Title string
	Items []MenuItem
}

// Lookup returns the ID of the item whose key is key.
func (m Menu) Lookup(key string) (id string, ok bool) {
	for _, it := range m.Items {
		if it.Key == key {
			return it.ID, true
		}
	}
	return "", false
}
