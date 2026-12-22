package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"moshpit/internal/session"
)

func (s *server) registerProject(path string) (session.Project, bool) {
	if project, ok := s.project(path); ok {
		return project, false
	}
	name := filepath.Base(path)
	for _, other := range s.state.Projects {
		if other.Name == name {
			name = path
			break
		}
	}
	project := session.Project{Name: name, Path: path}
	s.state.Projects = append(s.state.Projects, project)
	return project, true
}

// The server's working directory belongs to the first terminal that started
// it. Resolve relative input against the requesting terminal's attach path.
func projectPath(cwd, input string) (string, error) {
	if strings.IndexFunc(input, unicode.IsControl) >= 0 {
		return "", errors.New("Remove control characters from the path")
	}
	if input == "~" || strings.HasPrefix(input, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, input[1:]), nil
	}
	if filepath.IsAbs(input) {
		return filepath.Clean(input), nil
	}
	return filepath.Join(cwd, input), nil
}

func listDirs(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		name := entry.Name()
		if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(path, name))
			if err != nil || !info.IsDir() {
				continue
			}
		} else if !entry.IsDir() {
			continue
		}
		dirs = append(dirs, name+"/")
	}
	return dirs, nil
}

func (s *server) projectRequest(p *peer, cmd session.Command) {
	s.workers.Go(func() {
		path, err := projectPath(p.cwd, cmd.Path)
		if cmd.Kind == session.ListDirs {
			e := session.Event{Kind: session.Directories, Path: cmd.Path}
			if err == nil {
				e.Dirs, err = listDirs(path)
			}
			if err != nil {
				e.Notice = err.Error()
			}
			s.post(func() { s.send(p, e) })
			return
		}
		if cmd.Path == "" {
			err = errors.New("Enter a directory path")
		}
		if err == nil {
			var info os.FileInfo
			info, err = os.Stat(path)
			if err == nil && !info.IsDir() {
				err = errors.New("Choose a directory, not a file")
			}
		}
		s.post(func() {
			if err != nil {
				s.fail(p, cmd, err)
				return
			}
			project, added := s.registerProject(path)
			if added {
				if err := s.save(0); err != nil {
					s.state.Projects = s.state.Projects[:len(s.state.Projects)-1]
					s.fail(p, cmd, err)
					return
				}
			}
			for client := range s.clients {
				if client.attached && (added || client == p) {
					s.send(client, session.Event{Kind: session.ProjectAdded, Project: &project, Self: client == p})
				}
			}
		})
	})
}
