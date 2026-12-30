package luaplugin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/luavm"
	"github.com/napisani/muxsy/internal/plugins"
)

// plugin is the table the source is called with: what it registers with,
// and what it reaches.
func (s *state) plugin() (*lua.LTable, error) {
	table := s.l.NewTable()
	table.RawSetString("id", lua.LString(s.host.ID))
	settings, err := luavm.DecodeJSON(s.l, s.host.Settings)
	if err != nil {
		return nil, err
	}
	table.RawSetString("settings", settings)
	s.set(table, map[string]lua.LGFunction{
		"operation":    s.registers("operation", s.operation),
		"tool":         s.registers("tool", s.tool),
		"on":           s.registers("on", s.on),
		"schedule":     s.registers("schedule", s.schedule),
		"instructions": s.registers("instructions", s.instructions),
		"dispose":      s.registers("dispose", s.dispose),
		"configure":    s.registers("configure", s.configure),
		"needs":        s.registers("needs", s.needsConfiguration),
		"array":        func(l *lua.LState) int { l.Push(luavm.MarkArray(l, l.OptTable(1, l.NewTable()))); return 1 },
		"log":          s.log,
	})
	s.set(table, map[string]lua.LGFunction{
		"publish": s.acts("publish", func(l *lua.LState) int {
			signal := l.CheckString(1)
			if signal == "" || len(signal) > 100 {
				l.RaiseError("plugin.publish: a signal is up to 100 characters")
			}
			s.host.Publish(signal)
			return 0
		}),
		"run_command": s.acts("run_command", func(l *lua.LState) int {
			return luavm.RunCommand(s.ctx, l, "plugin.run_command", func(on host.Name) (command.Runner, error) {
				if on != host.Local || s.host.Commands == nil {
					return nil, fmt.Errorf(`commands run on "local" only, the host the plugin is installed on`)
				}
				return s.host.Commands, nil
			})
		}),
	})
	json := s.l.NewTable()
	json.RawSetString("null", luavm.JSONNull(s.l))
	s.set(json, map[string]lua.LGFunction{"encode": s.jsonEncode, "decode": s.jsonDecode})
	table.RawSetString("json", json)
	secrets := s.l.NewTable()
	s.set(secrets, map[string]lua.LGFunction{"get": s.acts("secrets.get", s.secret)})
	table.RawSetString("secrets", secrets)
	stored := s.stored("")
	s.set(stored, map[string]lua.LGFunction{"session": s.acts("store.session", func(l *lua.LState) int {
		session := l.CheckString(1)
		if session == "" {
			l.RaiseError("plugin.store.session: name a session by its id, such as s4")
		}
		l.Push(s.stored(session))
		return 1
	})})
	table.RawSetString("store", stored)
	http := s.l.NewTable()
	s.set(http, map[string]lua.LGFunction{
		"request": s.acts("http.request", s.request),
		"get":     s.acts("http.get", s.get),
		"post":    s.acts("http.post", s.post),
	})
	table.RawSetString("http", http)
	muxsy := s.l.NewTable()
	s.set(muxsy, map[string]lua.LGFunction{
		"call":       s.acts("muxsy.call", s.muxsyCall),
		"sessions":   s.acts("muxsy.sessions", s.lister(s.host.Muxsy.Sessions)),
		"agents":     s.acts("muxsy.agents", s.lister(s.host.Muxsy.Agents)),
		"last_reply": s.acts("muxsy.last_reply", s.lastReply),
	})
	table.RawSetString("muxsy", muxsy)
	return table, nil
}

func (s *state) set(table *lua.LTable, functions map[string]lua.LGFunction) {
	for name, function := range functions {
		table.RawSetString(name, s.l.NewFunction(function))
	}
}

// registers is a function for the source's top level only: what a plugin
// registers is known before any of it runs.
func (s *state) registers(name string, function lua.LGFunction) lua.LGFunction {
	return func(l *lua.LState) int {
		if !s.loading {
			l.RaiseError("plugin.%s: register while the backend loads, not from a handler", name)
		}
		return function(l)
	}
}

// acts is a function for handlers only: loading a backend starts no work.
func (s *state) acts(name string, function lua.LGFunction) lua.LGFunction {
	return func(l *lua.LState) int {
		if s.loading {
			l.RaiseError("plugin.%s: call it from a handler, not while the backend loads", name)
		}
		return function(l)
	}
}

func (s *state) handle(kind plugins.Kind, name string, function *lua.LFunction) {
	s.handlers[key(kind, name)] = append(s.handlers[key(kind, name)], function)
}

// handler reads name, spec, function.
func (s *state) handler(l *lua.LState, kind plugins.Kind) plugins.Handler {
	name, spec, function := l.CheckString(1), l.CheckTable(2), l.CheckFunction(3)
	if len(s.handlers[key(kind, name)]) > 0 {
		l.RaiseError("%s %s is registered twice", kind, name)
	}
	handler := plugins.Handler{Name: name, Timeout: seconds(l, spec, "timeout")}
	if description, ok := spec.RawGetString("description").(lua.LString); ok {
		handler.Description = string(description)
	}
	for field, into := range map[string]*json.RawMessage{"input": &handler.Input, "output": &handler.Output} {
		schema := spec.RawGetString(field)
		if schema == lua.LNil {
			continue
		}
		raw, err := luavm.EncodeJSON(l, schema)
		if err != nil {
			l.RaiseError("%s %s: %s: %s", kind, name, field, err)
		}
		*into = raw
	}
	s.handle(kind, name, function)
	return handler
}

func (s *state) operation(l *lua.LState) int {
	s.registered.Operations = append(s.registered.Operations, s.handler(l, plugins.Operation))
	return 0
}

func (s *state) tool(l *lua.LState) int {
	s.registered.Tools = append(s.registered.Tools, s.handler(l, plugins.Tool))
	return 0
}

func (s *state) on(l *lua.LState) int {
	event, function := l.CheckString(1), l.CheckFunction(2)
	if len(s.handlers[key(plugins.Event, event)]) == 0 {
		s.registered.Events = append(s.registered.Events, event)
	}
	s.handle(plugins.Event, event, function)
	return 0
}

func (s *state) schedule(l *lua.LState) int {
	name, when, function := l.CheckString(1), l.CheckTable(2), l.CheckFunction(3)
	if len(s.handlers[key(plugins.Scheduled, name)]) > 0 {
		l.RaiseError("schedule %s is registered twice", name)
	}
	schedule, err := readSchedule(when)
	if err != nil {
		l.RaiseError("schedule %s: %s", name, err)
	}
	s.registered.Schedules = append(s.registered.Schedules, plugins.Schedule{Name: name, When: schedule})
	s.handle(plugins.Scheduled, name, function)
	return 0
}

// readSchedule reads every = "5m", or daily = "09:00" with weekdays.
func readSchedule(when *lua.LTable) (automations.Schedule, error) {
	var schedule automations.Schedule
	if every, ok := when.RawGetString("every").(lua.LString); ok {
		interval, err := automations.ParseEvery(string(every))
		if err != nil {
			return schedule, err
		}
		schedule.Every = interval
	}
	if daily, ok := when.RawGetString("daily").(lua.LString); ok {
		clock, err := automations.ParseClock(string(daily))
		if err != nil {
			return schedule, err
		}
		schedule.Daily = &clock
	}
	if days, ok := when.RawGetString("weekdays").(*lua.LTable); ok {
		for index := 1; index <= days.Len(); index++ {
			day, err := automations.ParseWeekday(days.RawGetInt(index).String())
			if err != nil {
				return schedule, err
			}
			schedule.Weekdays = append(schedule.Weekdays, day)
		}
	}
	return schedule, schedule.Validate()
}

func (s *state) instructions(l *lua.LState) int {
	s.registered.Instructions = strings.TrimSpace(s.registered.Instructions + "\n" + l.CheckString(1))
	return 0
}

func (s *state) dispose(l *lua.LState) int {
	s.handle(plugins.Dispose, "", l.CheckFunction(1))
	return 0
}

// configure checks the plugin's settings against its schema, fills in the
// schema's defaults and returns them. Settings that do not fit stop the
// backend and tell the person what to set.
func (s *state) configure(l *lua.LState) int {
	raw, err := luavm.EncodeJSON(l, l.CheckTable(1))
	if err != nil {
		l.RaiseError("plugin.configure: %s", err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		l.RaiseError("plugin.configure: %s", err)
	}
	checked, err := schema.Resolve(nil)
	if err != nil {
		l.RaiseError("plugin.configure: %s", err)
	}
	if len(raw) > 32<<10 {
		l.RaiseError("plugin.configure: settings schema is larger than 32 KiB")
	}
	s.registered.SettingsSchema = raw
	settings := make(map[string]any)
	err = json.Unmarshal(s.host.Settings, &settings)
	if err == nil {
		err = checked.ApplyDefaults(&settings)
	}
	if err == nil {
		err = checked.Validate(settings)
	}
	if err != nil {
		s.needs = fmt.Sprintf("plugins[%q].settings in init.lua: %s", s.host.ID, err)
		l.RaiseError("%s", s.needs)
	}
	l.Push(luavm.JSONValue(l, settings))
	return 1
}

func (s *state) needsConfiguration(l *lua.LState) int {
	s.needs = l.CheckString(1)
	l.RaiseError("%s", s.needs)
	return 0
}

func (s *state) log(l *lua.LState) int {
	parts := make([]string, 0, l.GetTop())
	for index := 1; index <= l.GetTop(); index++ {
		value := l.Get(index)
		if table, ok := value.(*lua.LTable); ok {
			if raw, err := luavm.EncodeJSON(l, table); err == nil {
				parts = append(parts, string(raw))
				continue
			}
		}
		parts = append(parts, value.String())
	}
	s.host.Log(strings.Join(parts, " "))
	return 0
}

func (s *state) jsonEncode(l *lua.LState) int {
	raw, err := luavm.EncodeJSON(l, l.CheckAny(1))
	if err != nil {
		l.RaiseError("plugin.json.encode: %s", err)
	}
	l.Push(lua.LString(raw))
	return 1
}

func (s *state) jsonDecode(l *lua.LState) int {
	value, err := luavm.DecodeJSON(l, json.RawMessage(l.CheckString(1)))
	if err != nil {
		l.Push(lua.LNil)
		l.Push(lua.LString(err.Error()))
		return 2
	}
	l.Push(value)
	return 1
}

func (s *state) secret(l *lua.LState) int {
	name := l.CheckString(1)
	value, ok, err := s.host.Secrets.Get(s.ctx, name)
	if err != nil {
		l.RaiseError("plugin.secrets.get: %s", err)
	}
	if !ok {
		l.RaiseError("plugin.secrets.get: init.lua names no secret %q for %s", name, s.host.ID)
	}
	l.Push(lua.LString(value))
	return 1
}

// stored is the functions over the values of one Session, or of the host.
func (s *state) stored(session string) *lua.LTable {
	table := s.l.NewTable()
	s.set(table, map[string]lua.LGFunction{
		"get": s.acts("store.get", func(l *lua.LState) int {
			raw, _, err := s.host.Store.Get(s.ctx, session, l.CheckString(1))
			if err != nil {
				l.RaiseError("plugin.store.get: %s", err)
			}
			value, err := luavm.DecodeJSON(l, raw)
			if err != nil {
				l.RaiseError("plugin.store.get: %s", err)
			}
			l.Push(value)
			return 1
		}),
		"set": s.acts("store.set", func(l *lua.LState) int {
			name, value := l.CheckString(1), l.CheckAny(2)
			var raw json.RawMessage
			if value != lua.LNil {
				var err error
				if raw, err = luavm.EncodeJSON(l, value); err != nil {
					l.RaiseError("plugin.store.set: %s", err)
				}
			}
			if err := s.host.Store.Set(s.ctx, session, name, raw); err != nil {
				l.RaiseError("plugin.store.set: %s", err)
			}
			return 0
		}),
		"delete": s.acts("store.delete", func(l *lua.LState) int {
			if err := s.host.Store.Set(s.ctx, session, l.CheckString(1), nil); err != nil {
				l.RaiseError("plugin.store.delete: %s", err)
			}
			return 0
		}),
		"keys": s.acts("store.keys", func(l *lua.LState) int {
			keys, err := s.host.Store.Keys(s.ctx, session, l.OptString(1, ""))
			if err != nil {
				l.RaiseError("plugin.store.keys: %s", err)
			}
			l.Push(luavm.MarkArray(l, luaStrings(l, keys)))
			return 1
		}),
	})
	return table
}

func luaStrings(l *lua.LState, texts []string) *lua.LTable {
	list := l.CreateTable(len(texts), 0)
	for _, text := range texts {
		list.Append(lua.LString(text))
	}
	return list
}

// fetch makes a request from options and returns its answer, or nil and why
// there is none.
func (s *state) fetch(l *lua.LState, method, url string, options *lua.LTable) int {
	request := plugins.Request{Method: strings.ToUpper(method), URL: url, Headers: map[string]string{}}
	if headers, ok := options.RawGetString("headers").(*lua.LTable); ok {
		headers.ForEach(func(name, value lua.LValue) { request.Headers[name.String()] = value.String() })
	}
	if body, ok := options.RawGetString("body").(lua.LString); ok {
		request.Body = string(body)
	}
	if value := options.RawGetString("json"); value != lua.LNil {
		raw, err := luavm.EncodeJSON(l, value)
		if err != nil {
			l.RaiseError("plugin.http: json: %s", err)
		}
		request.Body = string(raw)
		request.Headers["Content-Type"] = "application/json"
	}
	ctx := s.ctx
	if timeout := seconds(l, options, "timeout"); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	response, err := s.host.HTTP.Fetch(ctx, request)
	if err != nil {
		l.Push(lua.LNil)
		l.Push(lua.LString(err.Error()))
		return 2
	}
	answer, headers := l.NewTable(), l.NewTable()
	for name, value := range response.Headers {
		headers.RawSetString(name, lua.LString(value))
	}
	answer.RawSetString("status", lua.LNumber(response.Status))
	answer.RawSetString("headers", headers)
	answer.RawSetString("body", lua.LString(response.Body))
	if strings.Contains(response.Headers["content-type"], "json") {
		if value, err := luavm.DecodeJSON(l, json.RawMessage(response.Body)); err == nil {
			answer.RawSetString("json", value)
		}
	}
	l.Push(answer)
	return 1
}

func (s *state) request(l *lua.LState) int {
	options := l.CheckTable(1)
	method, url := "GET", ""
	if value, ok := options.RawGetString("method").(lua.LString); ok {
		method = string(value)
	}
	if value, ok := options.RawGetString("url").(lua.LString); ok {
		url = string(value)
	}
	return s.fetch(l, method, url, options)
}

func (s *state) get(l *lua.LState) int {
	return s.fetch(l, "GET", l.CheckString(1), l.OptTable(2, l.NewTable()))
}

func (s *state) post(l *lua.LState) int {
	return s.fetch(l, "POST", l.CheckString(1), l.OptTable(2, l.NewTable()))
}

func (s *state) muxsyCall(l *lua.LState) int {
	method := l.CheckString(1)
	params, err := luavm.EncodeJSON(l, l.OptTable(2, l.NewTable()))
	if err != nil {
		l.RaiseError("plugin.muxsy.call: %s", err)
	}
	answer, err := s.host.Muxsy.Call(s.ctx, method, params)
	if err != nil {
		l.RaiseError("%s: %s", method, err)
	}
	value, err := luavm.DecodeJSON(l, answer)
	if err != nil {
		l.RaiseError("%s: %s", method, err)
	}
	l.Push(value)
	return 1
}

func (s *state) lister(list func(context.Context, host.Name) ([]hook.Value, error)) lua.LGFunction {
	return func(l *lua.LState) int {
		rows, err := list(s.ctx, host.Name(l.OptString(1, "")))
		if err != nil {
			l.RaiseError("%s", err)
		}
		table := luavm.MarkArray(l, l.CreateTable(len(rows), 0))
		for _, row := range rows {
			table.Append(luavm.ToLua(l, row))
		}
		l.Push(table)
		return 1
	}
}

func (s *state) lastReply(l *lua.LState) int {
	reply, err := s.host.Muxsy.LastReply(s.ctx, l.CheckString(1))
	if err != nil {
		l.RaiseError("plugin.muxsy.last_reply: %s", err)
	}
	l.Push(lua.LString(reply))
	return 1
}
