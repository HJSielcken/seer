package mcp

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HJSielcken/seer/internal/core"
	"github.com/HJSielcken/seer/internal/videocheck"
)

// checkWait is how long an answer waits for a check to finish. Claude's apps
// give up on a tool that takes much longer.
const checkWait = 45 * time.Second

type checkIn struct {
	titleIn
	Season  int    `json:"season,omitempty" jsonschema:"of a series, with episode"`
	Episode int    `json:"episode,omitempty"`
	FileID  int64  `json:"fileId,omitempty" jsonschema:"id of a file in get_title, when the title has several"`
	Path    string `json:"path,omitempty" jsonschema:"or a file in the library or download folders, instead of a title"`
	From    string `json:"from,omitempty" jsonschema:"check only from this time in the video, such as 32:00, 1:02:03 or a number of seconds"`
	To      string `json:"to,omitempty" jsonschema:"and only until this time"`
	Quick   bool   `json:"quick,omitempty" jsonschema:"only read the file, which takes a minute or so: finds missing parts and a file that is cut off, but not a damaged picture"`
	Again   bool   `json:"again,omitempty" jsonschema:"check anew, instead of giving the result of before"`
	Stop    bool   `json:"stop,omitempty" jsonschema:"stop checking this file, or everything when no file is given"`
}

type checkOut struct {
	core.VideoCheckState
	Verdict string `json:"verdict"`
}

func (s *Server) checkTools(srv *sdk.Server) {
	tool(s, srv, "check_video", "Check a video file", reads, "Checks a video file for damage: reads it, decodes the picture and all sound with ffmpeg, and tells at which times something is broken, missing or cut off, and where the bit rate peaks. Changes nothing. "+
		"For a complaint about one moment, check a few minutes around it with from and to: that is quick. A whole file can take half an hour or more, longest in 4K. The answer comes after at most 45 seconds; when the state is still checking or waiting, call it again with the same input to see how far it is and what it found so far. Files are checked one at a time.",
		func(ctx context.Context, in checkIn) (any, error) {
			titled := in.MediaID > 0 || in.TMDBID > 0
			if in.Stop && !titled && in.Path == "" {
				return map[string]any{"stopped": s.Svc.StopVideoChecks("")}, nil
			}
			path, err := s.checkPath(ctx, in, titled)
			if err != nil {
				return nil, err
			}
			if in.Stop {
				return map[string]any{"stopped": s.Svc.StopVideoChecks(path)}, nil
			}
			o := videocheck.Options{Quick: in.Quick}
			if in.From != "" {
				if o.From, err = videocheck.ParseClock(in.From); err != nil {
					return nil, err
				}
			}
			if in.To != "" {
				if o.To, err = videocheck.ParseClock(in.To); err != nil {
					return nil, err
				}
				if o.To <= o.From {
					return nil, errors.New("to has to be later than from")
				}
			}
			c, err := s.Svc.CheckVideo(s.Base, path, o, in.Again)
			if err != nil {
				return nil, err
			}
			wait, cancel := context.WithTimeout(ctx, checkWait)
			defer cancel()
			c.Wait(wait)
			st := c.State()
			return checkOut{st, verdict(st)}, nil
		})
}

func (s *Server) checkPath(ctx context.Context, in checkIn, titled bool) (string, error) {
	if in.Path != "" {
		return s.Svc.VideoAt(ctx, filepath.Clean(in.Path))
	}
	if !titled {
		return "", errors.New("give a title or a path")
	}
	m, err := s.title(ctx, in.titleIn)
	if err != nil {
		return "", err
	}
	if m.ID == 0 {
		return "", errors.New("this title isn't in the library")
	}
	return s.Svc.VideoFile(ctx, m, in.FileID, in.Season, in.Episode)
}

// verdict says what the outcome means, and what it doesn't.
func verdict(st core.VideoCheckState) string {
	switch {
	case st.State == "waiting":
		return "Another file is being checked first."
	case st.State == "checking":
		return "Not done yet. The problems are those found so far."
	case st.State != "done":
		return "The check didn't finish, so this says nothing about the rest of the file."
	case st.Report.Total > 0:
		return "Something is wrong with this file at the times given."
	case !st.Report.Decoded:
		return "Nothing is missing from what was read. The picture and the sound were not decoded, so they can still be damaged."
	}
	return "No damage found in what was checked. Slight damage in a picture can go unnoticed, and a device can still have trouble with a file that is fine."
}
