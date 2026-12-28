package pinesandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"go.pinesandbox.io/computer/internal/coordinator"
	"go.pinesandbox.io/computer/internal/terminalreason"
)

// LearnResult is the outcome of Learn and Refine.
type LearnResult struct {
	Learned bool            // a draft was saved
	Draft   json.RawMessage // the new version's record (name, version, status); nil when none was saved
	Reason  string          // why no draft was saved
}

// TeachResult is the outcome of Teach. When NeedsClarification is set, answer Questions
// by calling Teach again with the same goal, HandoffID and Clarifications.
type TeachResult struct {
	Taught             bool            // a draft was saved
	Draft              json.RawMessage // the new version's record; nil when none was saved
	NeedsClarification bool
	Questions          []string
	HandoffID          string // the demonstration the run read
	Reason             string // why no draft was saved, when no clarification is needed
}

// Learn authors a draft from the session's latest finished run and waits for the result;
// scaffold (optional) seeds the SKILL.md the author continues from. A run that fails, is
// canceled or is interrupted returns an error. A run takes minutes, and ending ctx stops
// the wait but not the run: to follow or cancel it yourself, use StartLearn.
func (s *Session) Learn(ctx context.Context, scaffold string) (*LearnResult, error) {
	run, err := s.StartLearn(ctx, scaffold)
	if err != nil {
		return nil, err
	}
	result, err := s.awaitAuthor(ctx, run)
	if err != nil {
		return nil, err
	}
	return learnResult(result)
}

// Teach authors a draft from a human demonstration toward goal and waits for the result,
// as Learn does. Use StartTeach to follow the run yourself.
func (s *Session) Teach(ctx context.Context, goal string, opts TeachOptions) (*TeachResult, error) {
	run, err := s.StartTeach(ctx, goal, opts)
	if err != nil {
		return nil, err
	}
	result, err := s.awaitAuthor(ctx, run)
	if err != nil {
		return nil, err
	}
	return teachResult(result, cmp.Or(run.HandoffID, opts.HandoffID))
}

// Refine revises an existing immutable skill version with your guidance and waits for the
// new draft, as Learn does. Use StartRefine to follow the run yourself.
func (s *Session) Refine(ctx context.Context, skill string, version int, guidance string) (*LearnResult, error) {
	run, err := s.StartRefine(ctx, skill, version, guidance)
	if err != nil {
		return nil, err
	}
	result, err := s.awaitAuthor(ctx, run)
	if err != nil {
		return nil, err
	}
	return learnResult(result)
}

// awaitAuthor follows a run to its result; a run that failed or was interrupted is an error.
func (s *Session) awaitAuthor(ctx context.Context, run *AuthorRun) (*AgentResult, error) {
	result, err := sessionCall(s, func(coord *coordinator.Client, ct string) (*AgentResult, error) {
		return coord.AwaitAuthor(ctx, s.readToken(ct), s.name, run.AuthorID)
	})
	switch {
	case err != nil:
		return nil, err
	case result == nil:
		return nil, errors.New("pinesandbox: the authoring run produced no result")
	case slices.Contains(terminalreason.AuthorFailed, result.TerminalReason):
		return nil, fmt.Errorf("pinesandbox: authoring run %s: %s", result.TerminalReason, result.Summary)
	case slices.Contains(terminalreason.AuthorInterrupted, result.TerminalReason):
		return nil, errors.New("pinesandbox: the authoring run was interrupted because the Computer's services restarted; run it again")
	}
	return result, nil
}

func learnResult(result *AgentResult) (*LearnResult, error) {
	switch result.TerminalReason {
	case TerminalDraftRegistered:
		draft, err := savedDraft(result)
		if err != nil {
			return nil, err
		}
		return &LearnResult{Learned: true, Draft: draft}, nil
	case TerminalClarificationRequested:
		return &LearnResult{Reason: "the run was too ambiguous to author a reliable skill — teach it instead"}, nil
	case TerminalNotReusable:
		return &LearnResult{Reason: cmp.Or(result.Summary, "the navigation is not a reusable skill")}, nil
	default:
		return nil, unknownAuthorReason(result)
	}
}

func teachResult(result *AgentResult, handoffID string) (*TeachResult, error) {
	switch result.TerminalReason {
	case TerminalDraftRegistered:
		draft, err := savedDraft(result)
		if err != nil {
			return nil, err
		}
		return &TeachResult{Taught: true, Draft: draft, HandoffID: handoffID}, nil
	case TerminalClarificationRequested:
		clarify := &TeachResult{NeedsClarification: true, HandoffID: handoffID}
		if result.Author != nil {
			clarify.Questions = result.Author.Questions
			clarify.HandoffID = cmp.Or(result.Author.HandoffID, handoffID)
		}
		return clarify, nil
	case TerminalNotReusable:
		return &TeachResult{HandoffID: handoffID, Reason: cmp.Or(result.Summary, "the demonstration is not a reusable skill")}, nil
	default:
		return nil, unknownAuthorReason(result)
	}
}

func savedDraft(result *AgentResult) (json.RawMessage, error) {
	if result.Author == nil || len(result.Author.Draft) == 0 {
		return nil, errors.New("pinesandbox: authoring run registered a draft without its metadata")
	}
	return result.Author.Draft, nil
}

func unknownAuthorReason(result *AgentResult) error {
	return fmt.Errorf("pinesandbox: unknown authoring terminal reason: %s", result.TerminalReason)
}
