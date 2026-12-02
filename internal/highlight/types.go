// Package highlight holds the types of syntax colouring.
package highlight

type Class int

const (
	Plain Class = iota
	Keyword
	Name
	Function
	Type
	String
	Number
	Operator
	Punctuation
	Comment
	Error
)

// Span is a piece of text with one class.
type Span struct {
	Text  string
	Class Class
}
