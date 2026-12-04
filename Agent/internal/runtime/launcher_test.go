package runtime

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"openice/internal/bundle"
	"openice/sdk"
)

type fakeLaunch struct {
	manifests map[string]sdk.Manifest
	prepared  []string
	launched  []string
	processes map[string]*fakeProcess
	fail      string
}

func TestExclusiveContractRejectsConflictingPlansBeforeLaunch(t *testing.T) {
	const kind = "vm_manager"
	first := sdk.Manifest{Package: "com.test.first", Version: "1.0.0", Types: []string{"plugin", kind}}
	second := sdk.Manifest{Package: "com.test.second", Version: "1.0.0", Types: []string{"plugin", kind}}
	target := sdk.Manifest{Package: "com.test.target", Version: "1.0.0", Dependencies: map[string]string{first.Package: "*", second.Package: "*"}}
	m, f, _ := launcherManager(t, first, second, target)
	m.cs = bundle.Contracts{kind: {Name: kind}}
	if err := m.Enable(target.Package); err == nil || !strings.Contains(err.Error(), kind) || len(f.launched) != 0 {
		t.Fatalf("both providers in the same plan: error %v, launches %v", err, f.launched)
	}
	if err := m.Enable(first.Package); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(second.Package); err == nil || !strings.Contains(err.Error(), first.Package) || len(f.launched) != 1 {
		t.Fatalf("running provider conflict: error %v, launches %v", err, f.launched)
	}
	if err := m.Disable(first.Package, false); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(second.Package); err != nil {
		t.Fatal(err)
	}
}

var errFakeLaunch = errors.New("plugin handshake failed")

func (f *fakeLaunch) Prepare(a bundle.Archive, _ string, _ bundle.Contracts) (Image, error) {
	p := a.Manifest.Package
	f.prepared = append(f.prepared, p)
	return Image{Executable: p, ExecutableSHA256: "exe:" + p, ArchiveSHA256: "archive:" + p}, nil
}

func (f *fakeLaunch) Launch(_ context.Context, req LaunchRequest, _ HostCallback) (Process, sdk.Manifest, error) {
	p := req.Package
	f.launched = append(f.launched, p)
	if p == f.fail {
		return nil, sdk.Manifest{}, errFakeLaunch
	}
	proc := &fakeProcess{done: make(chan struct{})}
	f.processes[p] = proc
	return proc, f.manifests[p], nil
}

type fakeProcess struct {
	sdk.Peer // The lifecycle tests do not issue plugin requests.
	done     chan struct{}
	stop     sync.Once
	http     func(sdk.Request) sdk.Response
}

func (p *fakeProcess) HTTP(_ context.Context, req sdk.Request) (sdk.Response, error) {
	return p.http(req), nil
}

func (p *fakeProcess) Close() error {
	p.stop.Do(func() { close(p.done) })
	return nil
}
func (p *fakeProcess) Wait() error { <-p.done; return nil }
func (p *fakeProcess) stopped() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

type launchTestStore struct {
	Store
	approved map[uint]string
}

func (s *launchTestStore) Transaction(_ context.Context, f func(StateTx) error) error { return f(s) }
func (s *launchTestStore) Enable(id uint, approved string) error {
	s.approved[id] = approved
	return nil
}
func (s *launchTestStore) Disable(id uint) error { delete(s.approved, id); return nil }

func launcherManager(t *testing.T, manifests ...sdk.Manifest) (*Manager, *fakeLaunch, *launchTestStore) {
	t.Helper()
	root := t.TempDir()
	f := &fakeLaunch{manifests: map[string]sdk.Manifest{}, processes: map[string]*fakeProcess{}}
	s := &launchTestStore{approved: map[uint]string{}}
	m := New(root, nil, s, f, NewLog(root))
	for i, manifest := range manifests {
		p := manifest.Package
		f.manifests[p] = manifest
		m.items[p] = &entry{archive: bundle.Archive{Manifest: manifest}, record: Record{ID: uint(i + 1), Package: p}, status: "disabled"}
	}
	t.Cleanup(m.Close)
	return m, f, s
}

func TestEnableRollsBackOnlyNewDependencyOnLaunchFailure(t *testing.T) {
	m, f, store := launcherManager(t, sdk.Manifest{Package: "existing", Version: "1.0.0"},
		sdk.Manifest{Package: "new", Version: "1.0.0"},
		sdk.Manifest{Package: "target", Version: "1.0.0", Dependencies: map[string]string{"new": "*", "existing": "*"}})
	if err := m.Enable("existing"); err != nil {
		t.Fatal(err)
	}
	f.fail = "target"
	if err := m.Enable("target"); !errors.Is(err, errFakeLaunch) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.launched, []string{"existing", "new", "target"}) {
		t.Fatalf("launch order: %v", f.launched)
	}
	if f.processes["existing"].stopped() || !f.processes["new"].stopped() {
		t.Fatal("rollback should stop only the new dependency")
	}
	for p, want := range map[string]string{"existing": "running", "new": "disabled", "target": "error"} {
		v, err := m.Get(p)
		if err != nil || v.Status != want || v.Enabled != (p == "existing") {
			t.Fatalf("%s: %+v, %v", p, v, err)
		}
	}
	if !reflect.DeepEqual(store.approved, map[uint]string{1: "archive:existing"}) {
		t.Fatalf("persisted approvals: %v", store.approved)
	}
}

func TestRestoreChecksExtractedArchiveBeforeLaunch(t *testing.T) {
	m, f, store := launcherManager(t, sdk.Manifest{Package: "plugin", Version: "1.0.0"})
	m.items["plugin"].record.Enabled = true
	m.items["plugin"].record.ApprovedArchive = "older archive"
	if err := m.Restore(); err == nil || !strings.Contains(err.Error(), "archive changed") {
		t.Fatalf("restore should report the archive approval failure: %v", err)
	}
	v, _ := m.Get("plugin")
	if v.Status != "error" || len(f.prepared) != 1 || len(f.launched) != 0 || len(store.approved) != 0 {
		t.Fatalf("restore: %+v; prepared %v, launched %v, approvals %v", v, f.prepared, f.launched, store.approved)
	}
}

func TestMismatchedRegistrationClosesLaunchedProcess(t *testing.T) {
	m, f, store := launcherManager(t, sdk.Manifest{Package: "plugin", Version: "1.0.0"})
	f.manifests["plugin"] = sdk.Manifest{Package: "plugin", Version: "2.0.0"}
	if err := m.Enable("plugin"); err == nil || err.Error() != "registration differs from manifest" {
		t.Fatalf("registration error: %v", err)
	}
	v, _ := m.Get("plugin")
	if !f.processes["plugin"].stopped() || v.Enabled || v.Status != "error" || len(store.approved) > 0 {
		t.Fatalf("mismatched registration: %+v; approvals %v", v, store.approved)
	}
}
