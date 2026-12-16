package tunnel

import (
	"encoding/binary"
	"os"
	"sync"
	"time"

	"github.com/aws/session-manager-plugin/src/config"
	"github.com/aws/session-manager-plugin/src/datachannel"
	"github.com/aws/session-manager-plugin/src/jsonutil"
	"github.com/aws/session-manager-plugin/src/log"
	"github.com/aws/session-manager-plugin/src/message"
	"github.com/aws/session-manager-plugin/src/sessionmanagerplugin/session"
	"github.com/aws/session-manager-plugin/src/sessionmanagerplugin/session/portsession"
	"github.com/aws/session-manager-plugin/src/version"
)

// SSM ends a session after some time without data (20 minutes by default, 1 at
// least). The connections of a tunnel share one smux stream, whose protocol has
// an empty frame (NOP) made for keeping it alive. The plugin does not send it
// on purpose, so that the idle timeout works; here it is sent while the tunnel
// is idle. The agent on the instance discards it: unlike opening a connection
// to the local port, it never reaches the remote host, where connections
// closed without a login can be logged or even get the instance blocked
// (max_connect_errors in MySQL).

// keepAliveEnv turns the keepalive on in the plugin process.
const keepAliveEnv = "SSM_HELPER_KEEPALIVE"

// keepAliveInterval is below the shortest idle timeout SSM accepts (1 minute).
const keepAliveInterval = 30 * time.Second

// smux frame header: version, command, payload length (2 bytes, little
// endian) and stream ID (4 bytes).
const smuxHeaderSize = 8

// smuxNOP is an empty frame of the protocol version the plugin uses (1).
var smuxNOP = []byte{1, 3, 0, 0, 0, 0, 0, 0}

// enableKeepAlive replaces the port session of the plugin when the app asked for it.
func enableKeepAlive() {
	if os.Getenv(keepAliveEnv) == "1" {
		session.Register(&keepAliveSession{})
	}
}

// keepAliveSession is the plugin's port session over a keepAliveChannel.
type keepAliveSession struct {
	portsession.PortSession
}

func (s *keepAliveSession) Initialize(log log.T, sessionVar *session.Session) {
	if usesSmux(log, sessionVar) {
		wrapped := *sessionVar
		channel := &keepAliveChannel{IDataChannel: sessionVar.DataChannel, lastSent: time.Now()}
		wrapped.DataChannel = channel
		sessionVar = &wrapped
		go func() {
			for range time.Tick(keepAliveInterval / 2) {
				channel.ping(log, time.Now())
			}
		}()
	}
	s.PortSession.Initialize(log, sessionVar)
}

// usesSmux reports whether the plugin will use smux: older agents get the raw
// bytes of a single connection, where an extra frame would corrupt the data.
// Same conditions as portsession.PortSession.Initialize.
func usesSmux(log log.T, s *session.Session) bool {
	var params portsession.PortParameters
	if err := jsonutil.Remarshal(s.SessionProperties, &params); err != nil {
		return false
	}
	return s.SessionType == config.PortPluginName &&
		params.Type == portsession.LocalPortForwardingType &&
		version.DoesAgentSupportTCPMultiplexing(log, s.DataChannel.GetAgentVersion())
}

// keepAliveChannel sends smuxNOP when nothing was sent for keepAliveInterval.
// The plugin sends the smux stream in chunks that can end in the middle of a
// frame, so it follows the frames and only adds one between two others.
type keepAliveChannel struct {
	datachannel.IDataChannel

	mu       sync.Mutex
	lastSent time.Time
	header   []byte // start of a header cut by the end of a chunk
	payload  int    // bytes of the current frame still to come
}

func (c *keepAliveChannel) SendInputDataMessage(log log.T, payloadType message.PayloadType, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if payloadType == message.Output {
		c.follow(data)
		c.lastSent = time.Now()
	}
	return c.IDataChannel.SendInputDataMessage(log, payloadType, data)
}

// SendFlag shares the sequence number of the data messages, so it takes the same lock.
func (c *keepAliveChannel) SendFlag(log log.T, flag message.PayloadTypeFlag) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.IDataChannel.SendFlag(log, flag)
}

func (c *keepAliveChannel) ping(log log.T, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Sub(c.lastSent) < keepAliveInterval || c.payload > 0 || len(c.header) > 0 {
		return
	}
	c.lastSent = now
	if err := c.IDataChannel.SendInputDataMessage(log, message.Output, smuxNOP); err != nil {
		log.Warnf("Failed to send the keepalive: %v", err)
	}
}

// follow advances through the frames of a chunk of the smux stream.
func (c *keepAliveChannel) follow(data []byte) {
	for len(data) > 0 {
		if c.payload > 0 {
			n := min(c.payload, len(data))
			c.payload -= n
			data = data[n:]
			continue
		}
		n := min(smuxHeaderSize-len(c.header), len(data))
		c.header = append(c.header, data[:n]...)
		data = data[n:]
		if len(c.header) == smuxHeaderSize {
			c.payload = int(binary.LittleEndian.Uint16(c.header[2:]))
			c.header = c.header[:0]
		}
	}
}
