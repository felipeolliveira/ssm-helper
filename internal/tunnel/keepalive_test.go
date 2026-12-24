package tunnel

import (
	"bytes"
	"io"
	"math/rand"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/session-manager-plugin/src/config"
	"github.com/aws/session-manager-plugin/src/datachannel"
	"github.com/aws/session-manager-plugin/src/log"
	"github.com/aws/session-manager-plugin/src/message"
	"github.com/aws/session-manager-plugin/src/sessionmanagerplugin/session"
	"github.com/xtaci/smux"
)

// fakeChannel hands the data messages to the agent side of the test.
type fakeChannel struct {
	datachannel.IDataChannel
	agent        io.Writer
	agentVersion string
	nops         atomic.Int32
}

func (f *fakeChannel) SendInputDataMessage(_ log.T, _ message.PayloadType, data []byte) error {
	if bytes.Equal(data, smuxNOP) {
		f.nops.Add(1)
	}
	_, err := f.agent.Write(data)
	return err
}

func (f *fakeChannel) GetAgentVersion() string { return f.agentVersion }

func TestKeepAliveOnlyWhenIdle(t *testing.T) {
	fake := &fakeChannel{agent: io.Discard}
	start := time.Now()
	c := &keepAliveChannel{IDataChannel: fake, lastSent: start}

	c.ping(nil, start.Add(keepAliveInterval-time.Second))
	if n := fake.nops.Load(); n != 0 {
		t.Fatalf("sent %d frames before the interval", n)
	}
	c.ping(nil, start.Add(keepAliveInterval))
	c.ping(nil, start.Add(keepAliveInterval+time.Second))
	if n := fake.nops.Load(); n != 1 {
		t.Fatalf("sent %d frames, want 1 per interval", n)
	}
}

func TestKeepAliveWaitsForTheEndOfTheFrame(t *testing.T) {
	fake := &fakeChannel{agent: io.Discard}
	c := &keepAliveChannel{IDataChannel: fake}
	later := time.Now().Add(time.Hour)
	frame := []byte{1, 2, 3, 0, 1, 0, 0, 0, 'a', 'b', 'c'}
	for i := range frame[:len(frame)-1] {
		c.SendInputDataMessage(nil, message.Output, frame[i:i+1])
		c.ping(nil, later)
		if fake.nops.Load() != 0 {
			t.Fatalf("frame sent after byte %d of another one", i+1)
		}
	}
	c.SendInputDataMessage(nil, message.Output, frame[len(frame)-1:])
	c.ping(nil, later)
	if fake.nops.Load() != 1 {
		t.Error("no frame sent after the end of the other one")
	}
}

// A real smux server, as in the agent, reads the stream with frames added in
// the middle of a transfer that is cut at random points.
func TestKeepAliveKeepsTheData(t *testing.T) {
	agentConn, toAgent := net.Pipe()
	plugin, mux := net.Pipe()
	fake := &fakeChannel{agent: toAgent}
	c := &keepAliveChannel{IDataChannel: fake}

	cfg := smux.DefaultConfig()
	cfg.KeepAliveDisabled = true
	server, err := smux.Server(agentConn, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := smux.Client(mux, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	// The transfer can end between a read and the ping, which then logs the
	// closed connection
	logger := log.NewMockLog()
	go func() {
		rnd := rand.New(rand.NewSource(1))
		buf := make([]byte, config.StreamDataPayloadSize)
		for {
			n, err := plugin.Read(buf[:1+rnd.Intn(len(buf))])
			if err != nil {
				return
			}
			if c.SendInputDataMessage(nil, message.Output, buf[:n]) != nil {
				return
			}
			c.ping(logger, time.Now().Add(time.Hour))
		}
	}()

	want := make([]byte, 1<<20)
	rand.New(rand.NewSource(2)).Read(want)
	go func() {
		stream, err := client.OpenStream()
		if err != nil {
			return
		}
		stream.Write(want)
		stream.Close()
	}()

	server.SetDeadline(time.Now().Add(20 * time.Second))
	stream, err := server.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	stream.SetReadDeadline(time.Now().Add(20 * time.Second))
	got, err := io.ReadAll(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("the data arrived changed")
	}
	if fake.nops.Load() == 0 {
		t.Error("no keepalive was sent during the transfer")
	}
}

func TestUsesSmux(t *testing.T) {
	for _, tt := range []struct {
		name, agent, kind string
		want              bool
	}{
		{"current agent", "3.3.1611.0", "LocalPortForwarding", true},
		{"agent without multiplexing", "3.0.100.0", "LocalPortForwarding", false},
		{"not port forwarding", "3.3.1611.0", "", false},
	} {
		s := &session.Session{
			DataChannel:       &fakeChannel{agentVersion: tt.agent},
			SessionType:       config.PortPluginName,
			SessionProperties: map[string]any{"portNumber": "443", "type": tt.kind},
		}
		if got := usesSmux(log.NewMockLog(), s); got != tt.want {
			t.Errorf("%s: usesSmux = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestEnableKeepAlive(t *testing.T) {
	original := session.SessionRegistry[config.PortPluginName]
	defer session.Register(original)

	t.Setenv(keepAliveEnv, "")
	enableKeepAlive()
	if session.SessionRegistry[config.PortPluginName] != original {
		t.Error("the port session was replaced without the variable")
	}
	t.Setenv(keepAliveEnv, "1")
	enableKeepAlive()
	if _, ok := session.SessionRegistry[config.PortPluginName].(*keepAliveSession); !ok {
		t.Error("the port session was not replaced")
	}
}
