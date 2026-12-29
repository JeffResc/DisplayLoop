// Package assets embeds all static files and HTML templates into the binary.
package assets

import "embed"

// app.css holds only the Tailwind classes used in the files below, so it must be
// regenerated when classes change. main.go is included for eventTypeClass.
//go:generate npx --yes tailwindcss@3.4.17 --no-autoprefixer --content ./templates/*.html,../cmd/displayloop/main.go --output static/app.css

//go:embed templates/*.html
var Templates embed.FS

//go:embed static
var Static embed.FS
