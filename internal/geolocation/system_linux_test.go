//go:build linux

package geolocation

import (
	"context"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type mockPortal struct {
	conn   *dbus.Conn
	denied atomic.Bool
}

func (p *mockPortal) CreateSession(map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	return "/org/freedesktop/portal/desktop/session/test", nil
}

func (p *mockPortal) Start(session dbus.ObjectPath, _ string, _ map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	request := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/test")
	go func() {
		time.Sleep(20 * time.Millisecond)
		if !p.denied.Load() {
			_ = p.conn.Emit("/org/freedesktop/portal/desktop", "org.freedesktop.portal.Location.LocationUpdated",
				session, map[string]dbus.Variant{"Latitude": dbus.MakeVariant(51.5), "Longitude": dbus.MakeVariant(-0.1)})
		}
		var code uint32
		if p.denied.Load() {
			code = 1
		}
		_ = p.conn.Emit(request, "org.freedesktop.portal.Request.Response", code, map[string]dbus.Variant{})
	}()
	return request, nil
}

func TestSystemLocationPortal(t *testing.T) {
	if os.Getenv("WEATHERWIDGET_TEST_PORTAL") != "1" {
		runner, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("dbus-run-session unavailable")
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(runner, "--", exe, "-test.run=^TestSystemLocationPortal$")
		cmd.Env = append(os.Environ(), "WEATHERWIDGET_TEST_PORTAL=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated portal test: %v\n%s", err, output)
		}
		return
	}

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.RequestName("org.freedesktop.portal.Desktop", dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	portal := &mockPortal{conn: conn}
	if err := conn.Export(portal, "/org/freedesktop/portal/desktop", "org.freedesktop.portal.Location"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pos, err := systemLocation(ctx)
	if err != nil || pos.Latitude != 51.5 || pos.Longitude != -0.1 {
		t.Fatalf("portal position = %+v, %v", pos, err)
	}
	portal.denied.Store(true)
	if _, err := systemLocation(ctx); err == nil {
		t.Fatal("expected permission denial")
	}
}
