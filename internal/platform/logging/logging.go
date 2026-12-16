// Package logging builds the shared slog setup: human text in development, // JSON for collectors in production.

package logging

import (
	"io"
	"log/slog"
)

// Options configures a logger.
type Options struct {
	Service string
	Version string
	Level   slog.Level
	Format  string //"text" for humans, "json", for log collectors
}

// New returns a logger that writes to w. Every line carries the service name
// and version, plus any attributes stored in the context with With.
func New(out io.Writer, options Options) *slog.Logger {
	opts := &slog.HandlerOptions{Level: options.Level}
	var handler slog.Handler
	if options.Format == "json" {
		handler = slog.NewJSONHandler(out, opts)
	} else {
		opts.ReplaceAttr = shortTime
		handler = slog.NewTextHandler(out, opts)
	}

	return slog.New(contextHandler{handler}).With(
		slog.String("service", options.Service),
		slog.String("version", options.Version),
	)
}

func shortTime(groups []string, attr slog.Attr) slog.Attr {
	if attr.Key == slog.TimeKey && len(groups) == 0 {
		attr.Value = slog.StringValue(attr.Value.Time().Format("15:04:05.000"))
	}
	return attr
}

// ParseLevel parses debug, info, warn or error, in upper or lower case.
func ParseLevel(text string) (slog.Level, error) {
	var level slog.Level
	err := level.UnmarshalText([]byte(text))
	return level, err
}
