// Package assets embeds all static files and HTML templates into the binary.
package assets

import "embed"

// Run go generate before go build: it creates the static files that are not in git.
//go:generate ./fetch.sh

// app.css holds only the Tailwind classes used in the files below, so it must be
// regenerated when classes change. main.go is included for eventTypeClass.
//go:generate npx --yes tailwindcss@3.4.17 --no-autoprefixer --content ./templates/*.html,../cmd/displayloop/main.go --output static/app.css

//go:embed templates/*.html
var Templates embed.FS

// Each file is named so that the build fails if go generate was not run.
//
//go:embed static/black.png static/app.css static/htmx-2.0.4.min.js static/novnc-1.6.0
var Static embed.FS
