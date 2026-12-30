package plugins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxResponse bounds what a plugin reads of one answer.
const maxResponse = 8 << 20

// HTTPClient makes plugins' requests from this host.
type HTTPClient struct{ Client *http.Client }

var _ Fetcher = HTTPClient{}

func (c HTTPClient) Fetch(ctx context.Context, request Request) (Response, error) {
	target, err := url.Parse(request.URL)
	if err != nil || target.Host == "" || target.Scheme != "https" && target.Scheme != "http" {
		return Response{}, errors.New("a request needs an http or https URL")
	}
	outgoing, err := http.NewRequestWithContext(ctx, request.Method, target.String(), strings.NewReader(request.Body))
	if err != nil {
		return Response{}, errors.New("the request's method or URL is not valid")
	}
	for name, value := range request.Headers {
		outgoing.Header.Set(name, value)
	}
	answer, err := c.Client.Do(outgoing)
	if err != nil {
		// A url.Error repeats the URL, whose query may hold a key.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return Response{}, fmt.Errorf("%s: %w", target.Host, err)
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxResponse+1))
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", target.Host, err)
	}
	if len(body) > maxResponse {
		return Response{}, fmt.Errorf("%s answered more than %d MiB", target.Host, maxResponse>>20)
	}
	headers := make(map[string]string, len(answer.Header))
	for name := range answer.Header {
		headers[strings.ToLower(name)] = answer.Header.Get(name)
	}
	return Response{Status: answer.StatusCode, Headers: headers, Body: string(body)}, nil
}
