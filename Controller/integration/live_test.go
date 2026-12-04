package integration

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRealControllerAndTwoAgents(t *testing.T) {
	agent, controller, bundles := os.Getenv("OPENICE_TEST_AGENT"), os.Getenv("OPENICE_TEST_CONTROLLER"), os.Getenv("OPENICE_TEST_BUNDLES")
	if agent == "" || controller == "" || bundles == "" {
		t.Skip("set OPENICE_TEST_AGENT, OPENICE_TEST_CONTROLLER and OPENICE_TEST_BUNDLES to run live binary smoke")
	}
	root := t.TempDir()
	cert, key, trust := certificate(t, root)
	aHome, bHome, cHome := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "controller")
	install(t, aHome, bundles)
	install(t, cHome, bundles)
	hasPresentation := installPresentation(t, aHome, bundles)
	aAddr, bAddr, cAddr := address(t), address(t), address(t)
	a := start(t, agent, "serve", "--home", aHome, "--listen", aAddr, "--tls-cert", cert, "--tls-key", key)
	b := start(t, agent, "serve", "--home", bHome, "--listen", bAddr, "--tls-cert", cert, "--tls-key", key)
	aKey := waitKey(t, a, aHome, "admin.key")
	bKey := waitKey(t, b, bHome, "admin.key")
	ctrl := start(t, controller, "serve", "--home", cHome, "--listen", cAddr, "--probe-interval", "0s")
	auth := waitKey(t, ctrl, cHome, "controller-api.key")
	base := "http://" + cAddr
	waitHTTP(t, ctrl, base+"/healthz")
	page := call(t, base, "", "GET", "/", nil, 200)
	if !bytes.Contains(page, []byte("/assets/")) {
		t.Fatalf("embedded production app missing: %s", page)
	}
	call(t, base, "", "GET", "/api/v1/agents", nil, 401)
	call(t, base, "", "GET", "/api/v1/tasks/absent", nil, 401)
	call(t, base, auth, "GET", "/api/v1/tasks/absent", nil, 404)
	group := id(t, call(t, base, auth, "POST", "/api/v1/groups", map[string]any{"name": "华东"}, 201))
	subgroup := id(t, call(t, base, auth, "POST", "/api/v1/groups", map[string]any{"name": "上海", "parent_id": group}, 201))
	wantField(t, call(t, base, auth, "PATCH", "/api/v1/groups/"+subgroup, map[string]any{"name": "上海机房"}, 200), "parent_id", group)
	wantField(t, call(t, base, auth, "PATCH", "/api/v1/groups/"+subgroup, map[string]any{"parent_id": ""}, 200), "name", "上海机房")
	wantField(t, call(t, base, auth, "PATCH", "/api/v1/groups/"+subgroup, map[string]any{"parent_id": group}, 200), "parent_id", group)
	call(t, base, auth, "PATCH", "/api/v1/groups/"+group, map[string]any{"name": "华东", "parent_id": subgroup}, 409)
	nodeA := id(t, call(t, base, auth, "POST", "/api/v1/agents", map[string]any{"name": "Agent A", "endpoint": "https://" + aAddr, "secret": aKey, "ca_pem": trust, "group_id": group, "tags": []string{"生产", "nvme"}}, 201))
	nodeB := id(t, call(t, base, auth, "POST", "/api/v1/agents", map[string]any{"name": "Agent B", "endpoint": "https://" + bAddr, "secret": strings.Repeat("0", 64), "ca_pem": trust, "group_id": subgroup}, 201))
	agentAPI := func(n string) string { return "/api/v1/agents/" + n }
	wantField(t, call(t, base, auth, "POST", agentAPI(nodeA)+"/test", nil, 200), "status", "online")
	wantField(t, call(t, base, auth, "POST", agentAPI(nodeB)+"/test", nil, 200), "status", "auth_failed")
	call(t, base, auth, "PATCH", agentAPI(nodeB), map[string]any{"secret": bKey}, 200)
	wantField(t, call(t, base, auth, "POST", agentAPI(nodeB)+"/test", nil, 200), "status", "online")
	call(t, base, auth, "DELETE", "/api/v1/groups/"+group, nil, 409)
	call(t, base, auth, "PATCH", agentAPI(nodeA), map[string]any{"group_id": subgroup}, 200)
	call(t, base, auth, "GET", agentAPI(nodeB)+"/vms", nil, 422)
	for _, what := range []string{"plugins", "contracts", "routes", "functions", "logs"} {
		call(t, base, auth, "GET", agentAPI(nodeA)+"/"+what, nil, 200)
	}
	if hasPresentation {
		t.Run("EchoSimulation", func(t *testing.T) {
			agent := agentAPI(nodeA)
			task := id(t, call(t, base, auth, "PUT", agent+"/plugins/com.example.presentation/state", map[string]any{"enabled": true}, 202))
			waitTask(t, base, auth, task)
			wantVMState(t, call(t, base, auth, "GET", agent+"/vms", nil, 200), "backup-node", "off")
			vm := agent + "/vms/backup-node"
			links := vm + "/console-links"
			call(t, base, auth, "GET", vm, nil, 200)
			grant := call(t, base, auth, "POST", links, map[string]any{"power": true}, 201)
			var link struct{ ID, Token string }
			if err := json.Unmarshal(grant, &link); err != nil || link.Token == "" || link.ID == "" {
				t.Fatal("invalid console grant response")
			}
			guest := "Console " + link.Token
			const guestVM = "/api/v1/vm-console"
			wantField(t, callAuthorized(t, base, guest, "GET", guestVM, nil, 200), "provider", "echo-simulator")
			callAuthorized(t, base, guest, "GET", "/api/v1/agents", nil, 401)
			task = id(t, callAuthorized(t, base, guest, "POST", guestVM+"/power", map[string]any{"action": "start"}, 202))
			waitTask(t, base, auth, task)
			wantField(t, callAuthorized(t, base, guest, "GET", guestVM+"/tasks/"+task, nil, 200), "status", "succeeded")
			call(t, base, auth, "DELETE", links+"/"+link.ID, nil, 204)
			callAuthorized(t, base, guest, "GET", guestVM, nil, 401)
			wantVMState(t, call(t, base, auth, "GET", agent+"/vms", nil, 200), "backup-node", "running")
			task = id(t, call(t, base, auth, "PUT", agent+"/plugins/com.example.presentation/route", map[string]any{"method": "POST", "path": "/vms/:id/power", "enabled": false}, 202))
			waitTask(t, base, auth, task)
			task = id(t, call(t, base, auth, "POST", agent+"/vms/backup-node/power", map[string]any{"action": "shutdown"}, 202))
			wantField(t, waitTaskStatus(t, base, auth, task, "failed"), "code", "CAPABILITY_UNSUPPORTED")
			wantVMState(t, call(t, base, auth, "GET", agent+"/vms", nil, 200), "backup-node", "running")
		})
	}
	remoteState := agentAPI(nodeA) + "/plugins/com.example.consumer/state"
	job := id(t, call(t, base, auth, "PUT", remoteState, map[string]any{"enabled": true}, 202))
	waitTask(t, base, auth, job)
	mustPlugin(t, call(t, base, auth, "GET", agentAPI(nodeA)+"/plugins", nil, 200), "com.example.consumer", "running")
	mustPlugin(t, call(t, base, auth, "GET", "/api/v1/plugins", nil, 200), "com.example.consumer", "disabled", "stopped")
	cfg := agentAPI(nodeA) + "/plugins/com.example.consumer/config"
	job = id(t, call(t, base, auth, "PUT", cfg, map[string]any{"greeting": "managed by Controller"}, 202))
	waitTask(t, base, auth, job)
	wantField(t, call(t, base, auth, "GET", cfg, nil, 200), "greeting", "managed by Controller")
	ctlPlugin := "/api/v1/plugins/com.example.consumer"
	call(t, base, auth, "PUT", ctlPlugin+"/state", map[string]any{"enabled": true}, 200)
	echo := "/p/com.example.consumer/echo"
	call(t, base, "", "POST", echo, map[string]any{"text": "one"}, 401)
	wantField(t, call(t, base, auth, "POST", echo, map[string]any{"text": "real sandbox"}, 200), "text", "real sandbox")
	call(t, base, auth, "PUT", ctlPlugin+"/route", map[string]any{"method": "POST", "path": "/echo", "enabled": false}, 200)
	call(t, base, auth, "POST", echo, map[string]any{"text": "route disabled"}, 503)
	job = id(t, call(t, base, auth, "PUT", agentAPI(nodeA)+"/plugins/com.example.consumer/route", map[string]any{"method": "POST", "path": "/echo", "enabled": false}, 202))
	waitTask(t, base, auth, job)
	if strings.Contains(string(call(t, base, auth, "GET", "/api/v1/audit", nil, 200)), aKey) {
		t.Fatal("audit leaked Agent key")
	}
	b.stop()
	wantField(t, call(t, base, auth, "POST", agentAPI(nodeB)+"/test", nil, 200), "status", "offline")
	ctrl.stop()
	restarted := start(t, controller, "serve", "--home", cHome, "--listen", cAddr, "--probe-interval", "0s")
	waitHTTP(t, restarted, base+"/healthz")
	wantField(t, call(t, base, auth, "GET", agentAPI(nodeA), nil, 200), "group_id", subgroup)
	waitTask(t, base, auth, job)
	call(t, base, auth, "POST", echo, map[string]any{"text": "route remains off"}, 503)
}

func call(t *testing.T, base, key, method, path string, body any, status int) []byte {
	t.Helper()
	auth := ""
	if key != "" {
		auth = "Bearer " + key
	}
	return callAuthorized(t, base, auth, method, path, body, status)
}
func callAuthorized(t *testing.T, base, auth, method, path string, body any, status int) []byte {
	t.Helper()
	b, _ := json.Marshal(body)
	if body == nil {
		b = nil
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s: got %d, want %d; %s", method, path, res.StatusCode, status, data)
	}
	return data
}
func id(t *testing.T, data []byte) string {
	t.Helper()
	var obj struct{ ID string }
	if err := json.Unmarshal(data, &obj); err != nil || obj.ID == "" {
		t.Fatalf("missing id: %s (%v)", data, err)
	}
	return obj.ID
}
func wantField(t *testing.T, data []byte, field, value string) {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil || obj[field] != value {
		t.Fatalf("expected %s=%s: %s (%v)", field, value, data, err)
	}
}
func mustPlugin(t *testing.T, data []byte, pkg string, states ...string) {
	t.Helper()
	var list []struct{ Package, Status string }
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Package == pkg {
			for _, s := range states {
				if s == p.Status {
					return
				}
			}
			t.Fatalf("plugin %s state %s, want %v", pkg, p.Status, states)
		}
	}
	t.Fatalf("plugin %s missing: %s", pkg, data)
}
func wantVMState(t *testing.T, data []byte, id, state string) {
	t.Helper()
	var vms []struct{ ID, State string }
	if err := json.Unmarshal(data, &vms); err != nil {
		t.Fatal(err)
	}
	for _, vm := range vms {
		if vm.ID == id {
			if vm.State != state {
				t.Fatalf("VM %s state %q, want %q", id, vm.State, state)
			}
			return
		}
	}
	t.Fatalf("VM %s missing: %s", id, data)
}
func waitTask(t *testing.T, base, key, id string) {
	t.Helper()
	waitTaskStatus(t, base, key, id, "succeeded")
}
func waitTaskStatus(t *testing.T, base, key, id, expected string) []byte {
	t.Helper()
	for deadline := time.Now().Add(18 * time.Second); time.Now().Before(deadline); time.Sleep(120 * time.Millisecond) {
		data := call(t, base, key, "GET", "/api/v1/tasks/"+id, nil, 200)
		var task struct{ ID, Status, Error string }
		if err := json.Unmarshal(data, &task); err != nil {
			t.Fatal(err)
		}
		if task.ID != id {
			t.Fatalf("task %s response returned %s", id, task.ID)
		}
		switch task.Status {
		case expected:
			return data
		case "succeeded", "failed", "unknown":
			t.Fatalf("task %s status=%s, want %s: %s", id, task.Status, expected, task.Error)
		}
	}
	t.Fatalf("task %s did not finish", id)
	return nil
}
func address(t *testing.T) string {
	t.Helper()
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	return socket.Addr().String()
}
func install(t *testing.T, home, bundles string) {
	t.Helper()
	dir := filepath.Join(home, "plugin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"provider.zip", "consumer.zip"} {
		data, err := os.ReadFile(filepath.Join(bundles, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func installPresentation(t *testing.T, home, bundles string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(bundles, "presentation.zip"))
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(home, "plugin", "presentation.zip"), data, 0600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(home, "Interface")
	if err = os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vm_manager.json", "vm_lookup.json", "vm_lookup.pb"} {
		data, err = os.ReadFile(filepath.Join("..", "..", "Agent", "Interface", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dest, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return true
}

type running struct {
	cmd     *exec.Cmd
	log     string
	stopped bool
}

func start(t *testing.T, binary string, args ...string) *running {
	t.Helper()
	dump, err := os.CreateTemp(t.TempDir(), "server-*.log")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, args...)
	cmd.Stdout = dump
	cmd.Stderr = dump
	if err = cmd.Start(); err != nil {
		dump.Close()
		t.Fatal(err)
	}
	dump.Close()
	r := &running{cmd: cmd, log: dump.Name()}
	t.Cleanup(r.stop)
	return r
}
func (r *running) stop() {
	if !r.stopped {
		r.stopped = true
		_ = r.cmd.Process.Kill()
		_ = r.cmd.Wait()
	}
}
func waitKey(t *testing.T, r *running, home, name string) string {
	t.Helper()
	path := filepath.Join(home, "data", "private", name)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(75 * time.Millisecond) {
		b, _ := os.ReadFile(path)
		if key := strings.TrimSpace(string(b)); len(key) == 64 {
			return key
		}
	}
	r.stop()
	data, _ := os.ReadFile(r.log)
	t.Fatalf("server did not initialize: %s", data)
	return ""
}
func waitHTTP(t *testing.T, r *running, u string) {
	t.Helper()
	client := &http.Client{Timeout: 300 * time.Millisecond}
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(90 * time.Millisecond) {
		res, err := client.Get(u)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return
			}
		}
	}
	r.stop()
	data, _ := os.ReadFile(r.log)
	t.Fatalf("server did not listen: %s", data)
}
func certificate(t *testing.T, dir string) (string, string, string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "OPENICE test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	key, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cPath, kPath := filepath.Join(dir, "test-cert.pem"), filepath.Join(dir, "test-key.pem")
	for target, data := range map[string][]byte{cPath: cert, kPath: pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key})} {
		if err = os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(fmt.Errorf("write certificate: %w", err))
		}
	}
	return cPath, kPath, string(cert)
}
