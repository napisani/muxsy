package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

type sessions struct {
	list   api.SessionList
	title  string
	client *apiclient.Client
}

type disconnected struct{ err error }

// All feed state belongs to the chain of next commands, never the view.
type sessionFeed struct {
	ctx        context.Context
	socket     string
	client     *apiclient.Client
	sub        *apiclient.Subscription
	mirror     *apiclient.Mirror
	generation string
	title      string
	stopClose  func() bool
}

func (f *sessionFeed) next() tea.Msg {
	if f.sub == nil {
		if err := f.connect(); err != nil {
			return disconnected{err}
		}
		return f.view()
	}
	for {
		event, err := f.sub.Next(f.ctx)
		if err != nil {
			f.stopClose()
			_ = f.client.Close()
			f.client, f.sub = nil, nil
			return disconnected{err}
		}
		if f.mirror.Apply(event) {
			return f.view()
		}
	}
}

func (f *sessionFeed) view() sessions {
	return sessions{list: f.mirror.List(), title: f.title, client: f.client}
}

func (f *sessionFeed) connect() error {
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	client, err := apiclient.Dial(ctx, f.socket)
	if err != nil {
		return err
	}
	defer func() {
		if f.client != client {
			_ = client.Close()
		}
	}()
	minimum := api.Protocol{Major: 3, Minor: 21}
	if client.Daemon.Before(minimum) {
		return fmt.Errorf("this example needs protocol %s for ui.config; the daemon speaks %s", minimum, client.Daemon)
	}
	block, err := client.UIConfig(ctx, ui)
	if err != nil {
		return err
	}
	var config struct{ Title string }
	if err := json.Unmarshal(block, &config); err != nil || config.Title == "" {
		config.Title = "Sessions"
	}
	params := api.SubscribeParams{Generation: f.generation}
	if f.mirror != nil {
		params.After = f.mirror.Seq()
	}
	initial, sub, err := client.Subscribe(ctx, params)
	if err != nil {
		return err
	}
	if initial.List != nil {
		f.mirror = apiclient.NewMirror(*initial.List, initial.Seq)
	}
	if f.mirror == nil {
		return errors.New("the daemon returned no initial snapshot")
	}
	for _, event := range initial.Events {
		f.mirror.Apply(event)
	}
	f.client, f.sub, f.generation, f.title = client, sub, initial.Generation, config.Title
	f.stopClose = context.AfterFunc(f.ctx, func() { _ = client.Close() })
	return nil
}
