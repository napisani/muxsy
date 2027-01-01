package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/host"
)

func automationZone(next time.Time) string {
	if name := time.Local.String(); name != "Local" {
		return name
	}
	// /etc/localtime may supply rules without an IANA name. Show the offset at the next firing.
	if next.IsZero() {
		next = time.Now()
	}
	return next.Local().Format("MST (UTC-07:00)")
}

func automationNotes(a api.Automation) []string {
	var notes []string
	if a.Run != "" {
		notes = append(notes, "Dynamic actions: targets and unattended access not tested.")
	}
	if a.Target != nil && a.Target.Session != "" && a.Target.Dir == "" {
		notes = append(notes, "Existing session required: no launch recipe.")
	}
	if a.Expect != "" {
		notes = append(notes, "Local prompts include the expectation and ask for an agent report. Reports are not independently verified.")
	} else if a.Prompt != "" {
		notes = append(notes, "No expected result set.")
	}
	if a.Prompt != "" {
		notes = append(notes, "Unattended access and delivery not tested.")
	}
	return notes
}

func (s *Server) automationAuthor(ctx context.Context, from *api.Sender) automations.Creator {
	if from == nil {
		return automations.Creator{Kind: "person", Pairing: s.pairedHost(ctx)}
	}
	return automations.Creator{Kind: "agent", Pairing: s.pairedHost(ctx), Agent: from.ID, Host: host.Name(from.Host), AgentKind: from.Kind, Session: from.Session}
}

func (s *Server) prepareAutomationUpdate(ctx context.Context, p *api.AutomationUpdateParams) error {
	add := api.AutomationAddParams{From: p.From}
	if err := s.prepareAutomationAdd(ctx, &add); err != nil {
		return err
	}
	p.From = add.From
	return nil
}

func (s *Server) updateAutomationToPeer(peer host.Name, p *api.AutomationUpdateParams) {
	add := api.AutomationAddParams{From: p.From}
	s.automationToPeer(peer, &add)
	p.From = add.From
}

func (s *Server) updateAutomation(ctx context.Context, p api.AutomationUpdateParams) (api.Automation, error) {
	engine, err := s.automationEngine()
	if err != nil {
		return api.Automation{}, err
	}
	name := s.automationName(p.Automation)
	if p.Changes.Run != nil {
		if err := program.Check(name, *p.Changes.Run); err != nil {
			return api.Automation{}, invalidParams(fmt.Errorf("run: %w", err))
		}
	}
	changes := automations.Changes(p.Changes)
	view, err := engine.Update(name, p.ExpectedRevision, changes, s.automationAuthor(ctx, p.From))
	if err != nil {
		return api.Automation{}, automationError(err)
	}
	return wireAutomation(s.deps.Self, view), nil
}

func (s *Server) reportAutomation(ctx context.Context, p api.AutomationReportParams) (api.AutomationReport, error) {
	engine, err := s.automationEngine()
	if err != nil {
		return api.AutomationReport{}, err
	}
	caller := s.callerOf(ctx, nil)
	if caller.network || !caller.isAgent || caller.plugin != "" || s.deps.Deliverer == nil {
		return api.AutomationReport{}, &api.Error{Code: api.CodeForbidden, Message: automations.ErrNotTurn.Error()}
	}
	turns, err := s.deps.Deliverer.ReportingTurn(ctx, caller.agent)
	if err != nil {
		return api.AutomationReport{}, err
	}
	report, err := engine.RecordReport(turns, automations.Report{
		Agent: caller.agent.ID, At: time.Now(), State: p.State, Summary: p.Summary, Ref: p.Ref,
	})
	if errors.Is(err, automations.ErrNotTurn) {
		return api.AutomationReport{}, &api.Error{Code: api.CodeForbidden, Message: err.Error()}
	}
	if err != nil {
		return api.AutomationReport{}, automationError(err)
	}
	return wireAutomationReport(report), nil
}
