package utilities 

import "context"

// SignRequest is what the library knows about the document being built.
type SignRequest struct {
	TemplateName string // template file you rendered
	HTML         string // rendered HTML
	CustomerName string
	AdvisorName  string
	City         string
	UserCo       uint
}

// SignHooks is filled in by the application. The library never imports signpdf.
type SignHooks struct {
	// Prepare returns the HTML to convert, an opaque state for Sign, and whether to sign.
	Prepare func(req SignRequest) (html string, state interface{}, signing bool, err error)
	// Sign signs unsignedPath into signedPath and returns the file to use afterwards.
	Sign func(ctx context.Context, state interface{}, unsignedPath, signedPath string) (string, error)
}

// Signing is nil unless the application sets it; then nothing changes (encryption as before).
var Signing *SignHooks