package command

import (
	"context"
	"errors"
	"net/url"
	"os"
	"runtime"
	"time"
)

// Browser opens web pages with the person's browser: $BROWSER, else what the
// system opens links with.
type Browser struct{ Runner Runner }

// Open shows page, which must be a web address: it can come from another
// host, and an opener takes files and programs too.
func (b Browser) Open(page string) error {
	link, err := url.Parse(page)
	if err != nil || link.Scheme != "https" && link.Scheme != "http" || link.Host == "" {
		return errors.New("that is no web address")
	}
	opener := os.Getenv("BROWSER")
	if opener == "" {
		opener = "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = b.Runner.Run(ctx, opener, link.String())
	return err
}
