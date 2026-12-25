//go:build linux

package geolocation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/godbus/dbus/v5"
)

func systemLocation(ctx context.Context) (coordinates, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return coordinates{}, err
	}
	defer conn.Close()
	const service = "org.freedesktop.portal.Desktop"
	const location = "org.freedesktop.portal.Location"
	portal := conn.Object(service, "/org/freedesktop/portal/desktop")
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	for _, rule := range [][]dbus.MatchOption{
		{dbus.WithMatchInterface("org.freedesktop.portal.Request"), dbus.WithMatchMember("Response")},
		{dbus.WithMatchInterface(location), dbus.WithMatchMember("LocationUpdated")},
	} {
		if err := conn.AddMatchSignalContext(ctx, rule...); err != nil {
			return coordinates{}, err
		}
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return coordinates{}, err
	}
	token := "weatherwidget_" + hex.EncodeToString(random[:])
	var session dbus.ObjectPath
	err = portal.CallWithContext(ctx, location+".CreateSession", 0, map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant(token),
		"accuracy":             dbus.MakeVariant(uint32(3)),
	}).Store(&session)
	if err != nil {
		return coordinates{}, err
	}
	defer conn.Object(service, session).Call("org.freedesktop.portal.Session.Close", dbus.FlagNoReplyExpected)
	var request dbus.ObjectPath
	err = portal.CallWithContext(ctx, location+".Start", 0, session, "", map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
	}).Store(&request)
	if err != nil {
		return coordinates{}, err
	}
	defer conn.Object(service, request).Call("org.freedesktop.portal.Request.Close", dbus.FlagNoReplyExpected)
	var started bool
	var pending *coordinates
	for {
		select {
		case <-ctx.Done():
			return coordinates{}, ctx.Err()
		case sig := <-signals:
			if sig == nil {
				return coordinates{}, fmt.Errorf("location portal disconnected")
			}
			if sig.Path == request && sig.Name == "org.freedesktop.portal.Request.Response" && len(sig.Body) >= 1 {
				code, ok := sig.Body[0].(uint32)
				if !ok || code != 0 {
					return coordinates{}, fmt.Errorf("location portal denied request")
				}
				started = true
				if pending != nil {
					return *pending, nil
				}
			}
			if sig.Name != location+".LocationUpdated" || len(sig.Body) < 2 || sig.Body[0] != session {
				continue
			}
			values, ok := sig.Body[1].(map[string]dbus.Variant)
			if !ok {
				return coordinates{}, fmt.Errorf("invalid location portal response")
			}
			lat, latOK := values["Latitude"].Value().(float64)
			lon, lonOK := values["Longitude"].Value().(float64)
			if !latOK || !lonOK {
				return coordinates{}, fmt.Errorf("location portal returned no coordinates")
			}
			pos := coordinates{lat, lon}
			if started {
				return pos, nil
			}
			pending = &pos
		}
	}
}
