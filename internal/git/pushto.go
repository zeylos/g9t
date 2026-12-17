package git

import (
	"context"
	"strings"
)

// checkPushState refuses when the state of the remote differs from the state that PushRemotes returned. An empty state refuses.
func (r *Repo) checkPushState(ctx context.Context, cfg remoteConfig, remote, state string) error {
	if state == "" {
		return ErrPushRemoteChanged
	}
	now, err := r.pushState(ctx, cfg, remote)
	if err != nil {
		return err
	}
	if now != state {
		return ErrPushRemoteChanged
	}
	return nil
}

// PushAt runs Push after it compares the state of t.Remote with the State of PushRemotes.
// It pushes nothing and returns ErrPushRemoteChanged when the state differs or is empty.
func (r *Repo) PushAt(ctx context.Context, t PushTarget, state string) (string, error) {
	if _, err := r.checkTarget(ctx, t); err != nil {
		return "", err
	}
	if err := r.checkRemoteState(ctx, t.Remote, state); err != nil {
		return "", err
	}
	return r.runWrite(ctx, "", nil, "push", "--end-of-options", t.Remote, "refs/heads/"+t.Branch+":"+t.RemoteRef)
}

// ForcePushAt runs ForcePush after it compares the state of t.Remote with the State of PushRemotes.
// It pushes nothing and returns ErrPushRemoteChanged when the state differs or is empty.
func (r *Repo) ForcePushAt(ctx context.Context, t PushTarget, state string) (string, error) {
	d, err := r.checkTarget(ctx, t)
	if err != nil {
		return "", err
	}
	if d.tracking == "" {
		return "", &NoTrackingError{Remote: t.Remote, Ref: t.RemoteRef}
	}
	if err := r.checkRemoteState(ctx, t.Remote, state); err != nil {
		return "", err
	}
	return r.runWrite(ctx, "", nil, "push", forceLease(t.RemoteRef), "--force-if-includes", "--end-of-options", t.Remote, "refs/heads/"+t.Branch+":"+t.RemoteRef)
}

func forceLease(ref string) string { return "--force-with-lease=" + ref }

func (r *Repo) checkRemoteState(ctx context.Context, remote, state string) error {
	cfg, err := r.readRemoteConfig(ctx)
	if err != nil {
		return err
	}
	return r.checkPushState(ctx, cfg, remote, state)
}

// PushBranchToAt pushes the branch to the same name on the remote and never changes the upstream.
// It applies the rules of a first push, except that the branch can have an upstream. It pushes nothing and returns ErrPushRemoteChanged when the state differs or is empty.
// It does not pass --no-follow-tags, like Push: with push.followTags=true git adds the annotated tags.
func (r *Repo) PushBranchToAt(ctx context.Context, remote, branch, state string) (string, error) {
	cfg, err := r.pushToCheck(ctx, remote, branch)
	if err != nil {
		return "", err
	}
	if err := r.checkPushState(ctx, cfg, remote, state); err != nil {
		return "", err
	}
	ref := "refs/heads/" + branch
	return r.runWrite(ctx, "", nil, "push", "--end-of-options", remote, ref+":"+ref)
}

// ForcePushBranchToAt is the force form of PushBranchToAt, with the lease of ForcePush.
// It returns a NoTrackingError when the repository has no remote-tracking ref of the branch on the remote.
func (r *Repo) ForcePushBranchToAt(ctx context.Context, remote, branch, state string) (string, error) {
	cfg, err := r.pushToCheck(ctx, remote, branch)
	if err != nil {
		return "", err
	}
	ref := "refs/heads/" + branch
	tracking, err := r.trackingOf(ctx, remote, ref)
	if err != nil {
		return "", err
	}
	if tracking == "" {
		return "", &NoTrackingError{Remote: remote, Ref: ref}
	}
	if err := r.checkPushState(ctx, cfg, remote, state); err != nil {
		return "", err
	}
	return r.runWrite(ctx, "", nil, "push", forceLease(ref), "--force-if-includes", "--end-of-options", remote, ref+":"+ref)
}

// trackingOf returns the remote-tracking ref of a remote ref, as the fetch refspecs of the remote map it. It is empty when the ref does not exist.
func (r *Repo) trackingOf(ctx context.Context, remote, ref string) (string, error) {
	specs, err := r.configLookup(ctx, "--get-all", "remote."+remote+".fetch")
	if err != nil {
		return "", err
	}
	tracking, ok := mapRefspec(specs, ref)
	if !ok || !strings.HasPrefix(tracking, "refs/") || otherSource(specs, tracking, ref) {
		return "", nil
	}
	res, err := r.result(ctx, "rev-parse", "--verify", "--quiet", tracking+"^{commit}")
	if err != nil || res.ExitCode != 0 {
		return "", err
	}
	return tracking, nil
}
