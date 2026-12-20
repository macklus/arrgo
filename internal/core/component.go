package core

// Field describes one setting of a configurable component (a source, a download module, a
// notifier...). The web renders the settings form from these.
type Field struct {
	Key      string
	Label    string
	Type     string // text | password | number | bool | textarea | select
	Default  string
	Help     string
	Options  []string // for select
	Required bool
}
