package core

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/HJSielcken/seer/internal/store"
)

// ProblemKinds are what can be wrong with a title.
var ProblemKinds = []string{"audio", "subtitles", "video", "other"}

var problemNames = map[string]string{"audio": "Wrong audio", "subtitles": "Bad subtitles", "video": "Broken or bad video", "other": "Something else"}

// ErrBadInput wraps what somebody has to change about what they sent.
type ErrBadInput struct{ error }

func badInput(text string) error { return ErrBadInput{errors.New(text)} }

const (
	maxNote         = 1000 // characters in a report, an answer or a reason
	maxOpenProblems = 25   // per person
)

// CleanNote tidies a short text that somebody typed.
func CleanNote(s string) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if utf8.RuneCountInString(s) > maxNote {
		return "", badInput("keep it under 1000 characters")
	}
	return s, nil
}

// ReportProblem records what is wrong with a title and tells who manages the
// library.
func (s *Service) ReportProblem(ctx context.Context, p store.Problem) (store.Problem, error) {
	var err error
	if p.Text, err = CleanNote(p.Text); err != nil {
		return p, err
	}
	if !slices.Contains(ProblemKinds, p.Kind) {
		return p, badInput("choose what is wrong")
	}
	if p.Kind == "other" && p.Text == "" {
		return p, badInput("say what is wrong")
	}
	m, err := s.Store.Media(ctx, p.MediaID)
	if err != nil {
		return p, err
	}
	if m.Type != "tv" {
		p.Season, p.Episode = nil, nil
	}
	if p.Season == nil {
		p.Episode = nil
	} else {
		eps, err := s.Store.Episodes(ctx, m.ID)
		if err != nil {
			return p, err
		}
		if !slices.ContainsFunc(eps, func(e store.Episode) bool {
			return e.Season == *p.Season && (p.Episode == nil || e.Episode == *p.Episode)
		}) {
			return p, badInput("this series has no such episode")
		}
	}
	open, err := s.Store.Problems(ctx, p.UserID, store.ProblemOpen, 0)
	if err != nil {
		return p, err
	}
	if len(open) >= maxOpenProblems {
		return p, badInput("you have a lot of open problems already. Wait for an answer first")
	}
	for _, o := range open {
		if o.MediaID == p.MediaID && o.Kind == p.Kind && same(o.Season, p.Season) && same(o.Episode, p.Episode) {
			return p, badInput("you already reported this")
		}
	}
	p.CreatedAt = s.Now().UTC()
	if err := s.Store.AddProblem(ctx, &p); err != nil {
		return p, err
	}
	s.tell(ctx, EventProblem, m, problemDetail(p)+" · reported by "+p.UserName, telling{text: problemText(p) + " Reported by " + p.UserName + ".", note: p.Text, page: "problems", except: p.UserID})
	return p, nil
}

// AnswerProblem answers and solves a problem, or opens it again. Who reported
// it is told when there is something new.
func (s *Service) AnswerProblem(ctx context.Context, id int64, answer string, solved bool, by store.User) (store.Problem, error) {
	answer, err := CleanNote(answer)
	if err != nil {
		return store.Problem{}, err
	}
	p, err := s.Store.Problem(ctx, id)
	if err != nil {
		return p, err
	}
	was := p
	p.Status, p.Answer = store.ProblemOpen, answer
	if solved {
		p.Status = store.ProblemSolved
	}
	if p.Status == was.Status && p.Answer == was.Answer {
		return p, nil
	}
	now := s.Now().UTC()
	p.AnsweredBy, p.AnsweredAt = by.Name, &now
	if err := s.Store.AnswerProblem(ctx, p); err != nil {
		return p, err
	}
	what := ""
	switch {
	case solved && was.Status == store.ProblemOpen:
		what = "solved by "
	case p.Answer != "" && p.Answer != was.Answer:
		what = "answered by "
	default:
		return p, nil // opened again, or an answer taken back
	}
	m, err := s.Store.Media(ctx, p.MediaID)
	if err != nil {
		return p, err
	}
	s.tell(ctx, EventAnswered, m, problemDetail(p)+" · "+what+by.Name,
		telling{text: problemText(p) + " " + Sentence(what+by.Name), note: p.Answer, page: "problems", only: p.UserID, asked: p.Tell, except: by.ID})
	return p, nil
}

func problemDetail(p store.Problem) string {
	var eps []int
	if p.Episode != nil {
		eps = []int{*p.Episode}
	}
	return epLabel(p.Season, eps) + problemNames[p.Kind]
}

// problemText is "Season 1, episode 5: wrong audio.".
func problemText(p store.Problem) string {
	var eps []int
	if p.Episode != nil {
		eps = []int{*p.Episode}
	}
	name := problemNames[p.Kind]
	if part := partName(p.Season, eps); part != "" {
		name = part + ": " + strings.ToLower(name[:1]) + name[1:]
	}
	return name + "."
}

func same(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
