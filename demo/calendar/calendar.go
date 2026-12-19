// Package calendar is a small calendar served as an MCP tool, for the
// demo: each user's events in memory, and three tools to list, create and
// delete them. Which user is decided by the agent token (see package
// guard), never by the arguments: an agent only ever sees the calendar of
// the user it acts for.
package calendar

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gitlab.com/nauri/katana-id/demo/guard"
)

// Event is one calendar entry.
type Event struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Start           time.Time `json:"start"`
	DurationMinutes int       `json:"duration_minutes"`
	Attendees       []string  `json:"attendees,omitempty"`
	CreatedBy       string    `json:"created_by"` // the agent
}

// Store holds every user's events.
type Store struct {
	mu     sync.Mutex
	events map[string][]Event
	next   int
}

// NewStore makes an empty store.
func NewStore() *Store { return &Store{events: map[string][]Event{}} }

// Events returns a user's events, earliest first.
func (s *Store) Events(user string) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.events[user])
	slices.SortFunc(out, func(a, b Event) int { return a.Start.Compare(b.Start) })
	return out
}

// CreateArgs are create_event's arguments: what the policy sees as the
// resource.
type CreateArgs struct {
	Title           string   `json:"title" jsonschema:"what the meeting is"`
	Start           string   `json:"start" jsonschema:"start time, RFC 3339, e.g. 2027-01-04T09:00:00+07:00"`
	DurationMinutes int      `json:"duration_minutes" jsonschema:"length in minutes"`
	Attendees       []string `json:"attendees,omitempty" jsonschema:"email addresses to invite"`
}

// DeleteArgs are delete_event's arguments.
type DeleteArgs struct {
	ID string `json:"id" jsonschema:"the event's id, from list_events"`
}

// ListResult is list_events's answer.
type ListResult struct {
	Events []Event `json:"events"`
}

// NewServer makes the MCP server. Guard it: its tools need a checked token.
func NewServer(store *Store) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "katana-demo-calendar", Version: "1.0.0"}, nil)

	mcp.AddTool(s, &mcp.Tool{Name: "list_events", Description: "List the user's calendar events, earliest first."},
		func(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ListResult, error) {
			user, _, err := who(req)
			if err != nil {
				return nil, ListResult{}, err
			}
			return nil, ListResult{Events: store.Events(user)}, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "create_event", Description: "Put a meeting on the user's calendar."},
		func(_ context.Context, req *mcp.CallToolRequest, in CreateArgs) (*mcp.CallToolResult, Event, error) {
			user, agent, err := who(req)
			if err != nil {
				return nil, Event{}, err
			}
			start, err := time.Parse(time.RFC3339, in.Start)
			if err != nil {
				return nil, Event{}, fmt.Errorf("start must be an RFC 3339 time, e.g. 2027-01-04T09:00:00+07:00")
			}
			if in.Title == "" || in.DurationMinutes <= 0 {
				return nil, Event{}, errors.New("give a title and a duration in minutes")
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			store.next++
			e := Event{ID: "ev_" + strconv.Itoa(store.next), Title: in.Title, Start: start, DurationMinutes: in.DurationMinutes, Attendees: in.Attendees, CreatedBy: agent}
			store.events[user] = append(store.events[user], e)
			return nil, e, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_event", Description: "Remove an event from the user's calendar."},
		func(_ context.Context, req *mcp.CallToolRequest, in DeleteArgs) (*mcp.CallToolResult, struct{}, error) {
			user, _, err := who(req)
			if err != nil {
				return nil, struct{}{}, err
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			evs := store.events[user]
			i := slices.IndexFunc(evs, func(e Event) bool { return e.ID == in.ID })
			if i < 0 {
				return nil, struct{}{}, fmt.Errorf("no event %s on this calendar", in.ID)
			}
			store.events[user] = slices.Delete(evs, i, i+1)
			return nil, struct{}{}, nil
		})
	return s
}

func who(req *mcp.CallToolRequest) (user, agent string, err error) {
	c := guard.Claims(req)
	if c == nil {
		return "", "", errors.New("no agent token: serve this tool behind guard")
	}
	return c.Subject, c.Actor.Subject, nil
}
