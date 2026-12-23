package server

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var worktreeAdjectives = []string{
	"amber", "arctic", "azure", "bold", "brave", "bright", "brisk", "calm",
	"clever", "cloudy", "coral", "cosmic", "crisp", "daring", "dusky", "eager",
	"fancy", "fast", "fiery", "fleet", "frosty", "gentle", "golden", "happy",
	"hidden", "icy", "indigo", "jade", "jolly", "keen", "kind", "lively",
	"lucky", "lunar", "mellow", "mighty", "misty", "nimble", "noble", "opal",
	"peach", "polar", "proud", "quick", "quiet", "rare", "red", "royal",
	"ruby", "sandy", "shy", "silent", "silver", "sleepy", "snowy", "solar",
	"steady", "stormy", "sunny", "swift", "tiny", "vivid", "wild", "wise",
}

var worktreeAnimals = []string{
	"badger", "bat", "bear", "beaver", "bee", "bison", "bobcat", "camel",
	"cobra", "crane", "crow", "deer", "dingo", "dove", "duck", "eagle",
	"elk", "falcon", "ferret", "finch", "fox", "frog", "gecko", "goat",
	"goose", "hare", "hawk", "heron", "horse", "ibis", "jaguar", "kite",
	"kiwi", "koala", "lemur", "lion", "llama", "lynx", "moose", "mouse",
	"newt", "otter", "owl", "panda", "parrot", "pony", "puma", "quail",
	"rabbit", "raven", "robin", "seal", "shark", "swan", "tiger", "trout",
	"turtle", "viper", "whale", "wolf", "wombat", "wren", "yak", "zebra",
}

func worktreeName() string {
	adjective := worktreeAdjectives[rand.IntN(len(worktreeAdjectives))]
	animal := worktreeAnimals[rand.IntN(len(worktreeAnimals))]
	return fmt.Sprintf("%s-%s-%06x", adjective, animal, rand.IntN(1<<24))
}

func createWorktree(ctx context.Context, dir, branch string, nextName func() string) (string, error) {
	root := filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+"-worktrees")
	for range 8 {
		name := nextName()
		path := filepath.Join(root, name)
		// Git accepts existing empty directories. Leave those alone, too.
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		target := branch
		if target == "" {
			target = "moshpit/" + name
			// A branch can outlive its checkout. Git's -b also guards against races.
			check := exec.CommandContext(ctx, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+target)
			check.Dir = dir
			if check.Run() == nil {
				continue
			}
		}
		git := exec.CommandContext(ctx, "git", "worktree", "add", "-b", target, path, "HEAD")
		git.Dir = dir
		if output, err := git.CombinedOutput(); err != nil {
			return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
		}
		return path, nil
	}
	return "", errors.New("could not find an unused worktree name")
}
