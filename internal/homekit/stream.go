package homekit

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/brutella/hap"
	"github.com/brutella/hap/characteristic"
	"github.com/brutella/hap/rtp"
	"github.com/brutella/hap/service"
	"github.com/brutella/hap/tlv8"
	"github.com/pion/srtp/v3"
)

// A stream management service owns at most one pending or running session.
type stream struct {
	mu      sync.Mutex
	source  string
	native  rtp.VideoCodecAttributes
	status  *characteristic.StreamingStatus
	active  *characteristic.Active
	current *session
}

type session struct {
	owner   string
	id      []byte
	answer  string
	conn    *net.UDPConn
	ssrc    uint32
	send    *srtp.Context
	receive *srtp.Context
	cancel  context.CancelFunc
	start   chan selectedVideo
	started bool
}

// HomeKit uses tag 5 for the video MTU; hap.RTPParams assigns it to tag 6.
type videoRTP struct {
	PayloadType byte   `tlv8:"1"`
	Interval    uint32 `tlv8:"4"` // IEEE 754 seconds
	MTU         uint16 `tlv8:"5,optional"`
}

type selectedVideo struct {
	Attributes rtp.VideoCodecAttributes `tlv8:"3"`
	RTP        videoRTP                 `tlv8:"4"`
}

type selection struct {
	Command rtp.SessionControlCommand `tlv8:"1"`
	Video   selectedVideo             `tlv8:"2"`
}

func bindStream(ctx context.Context, svc *service.CameraRTPStreamManagement, source string, native rtp.VideoCodecAttributes) {
	s := &stream{source: source, native: native, status: svc.StreamingStatus, active: characteristic.NewActive()}
	s.active.SetMinValue(0)
	s.active.SetMaxValue(1)
	s.active.SetStepValue(1)
	s.active.ValidVals = []int{0, 1}
	_ = s.active.SetValue(1)
	svc.AddC(s.active.C)
	s.setStatus(rtp.StreamingStatusAvailable)
	s.active.OnValueRemoteUpdate(func(int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.stop()
	})
	svc.SetupEndpoints.SetValueRequestFunc = func(v any, r *http.Request) (any, int) {
		var offer rtp.SetupEndpoints
		if !decode(v, &offer) || len(offer.SessionId) != 16 {
			log.Printf("HomeKit: invalid setup request from %s", r.RemoteAddr)
			return nil, hap.JsonStatusInvalidValueInRequest
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.current != nil || s.active.Value() == 0 {
			log.Printf("HomeKit: stream unavailable for %s", r.RemoteAddr)
			return nil, hap.JsonStatusResourceBusy
		}
		sess, err := setup(offer, r.RemoteAddr)
		if err != nil {
			log.Printf("HomeKit setup: %v", err)
			return nil, hap.JsonStatusInvalidValueInRequest
		}
		child, cancel := context.WithCancel(ctx)
		sess.cancel = cancel
		s.current = sess
		s.setStatus(rtp.StreamingStatusBusy)
		go s.run(child, sess)
		return sess.answer, 0
	}
	// Never expose negotiated SRTP keys in /accessories or to other controllers.
	svc.SetupEndpoints.ValueRequestFunc = func(r *http.Request) (any, int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r != nil && s.current != nil && r.RemoteAddr == s.current.owner {
			return s.current.answer, 0
		}
		return base64.StdEncoding.EncodeToString([]byte{2, 1, rtp.SessionStatusError}), 0
	}
	// Idle reads need a valid session-control TLV, without a previous session ID.
	svc.SelectedRTPStreamConfiguration.ValueRequestFunc = func(r *http.Request) (any, int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r != nil && s.current != nil && s.current.started && r.RemoteAddr == s.current.owner {
			return svc.SelectedRTPStreamConfiguration.C.Value(), 0
		}
		return base64.StdEncoding.EncodeToString([]byte{1, 3, 2, 1, rtp.SessionControlCommandTypeSuspend}), 0
	}
	svc.SelectedRTPStreamConfiguration.SetValueRequestFunc = s.selectStream
}

func (s *stream) run(ctx context.Context, sess *session) {
	select {
	case video := <-sess.start:
		path := s.source
		a := video.Attributes
		// Only the exact preview modes in MediaMTX have a transcoded path.
		if a != s.native && slices.Contains(previews, a) {
			path += fmt.Sprintf("_%dx%d_%d", a.Width, a.Height, a.Framerate)
		}
		log.Printf("HomeKit: %s requested %dx%d@%d, using %s", sess.owner, a.Width, a.Height, a.Framerate, path)
		if err := sess.play(ctx, path, video.RTP); err != nil && ctx.Err() == nil {
			log.Printf("HomeKit video: %v", err)
		}
	case <-time.After(15 * time.Second):
		log.Printf("HomeKit: no stream start after setup for %s", sess.owner)
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == sess {
		s.stop()
	}
}

func decode(v any, dst any) bool {
	str, ok := v.(string)
	if !ok || len(str) > 4096 {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(str)
	return err == nil && tlv8.Unmarshal(data, dst) == nil
}

func (s *stream) setStatus(status byte) {
	s.status.SetValue(encode(rtp.StreamingStatus{Status: status}))
}

func (s *stream) stop() {
	if s.current != nil {
		s.current.cancel()
		s.current.conn.Close()
		s.current = nil
	}
	if s.active.Value() == 0 {
		s.setStatus(rtp.StreamingStatusUnavailable)
	} else {
		s.setStatus(rtp.StreamingStatusAvailable)
	}
}

func (s *stream) selectStream(v any, r *http.Request) (any, int) {
	var cfg selection
	if !decode(v, &cfg) {
		log.Printf("HomeKit: invalid stream command from %s", r.RemoteAddr)
		return nil, hap.JsonStatusInvalidValueInRequest
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.current
	// Apple can close its UDP socket before sending End over HAP.
	if sess == nil && cfg.Command.Type == rtp.SessionControlCommandTypeEnd && len(cfg.Command.Identifier) == 16 {
		return nil, 0
	}
	if sess == nil || sess.owner != r.RemoteAddr || !bytes.Equal(cfg.Command.Identifier, sess.id) {
		log.Printf("HomeKit: no matching session for %s command=%d", r.RemoteAddr, cfg.Command.Type)
		return nil, hap.JsonStatusInvalidValueInRequest
	}
	switch cfg.Command.Type {
	case rtp.SessionControlCommandTypeStart:
		p := cfg.Video.RTP
		if sess.started || p.PayloadType < 96 || p.PayloadType > 127 || (p.MTU != 0 && p.MTU < 256) {
			return nil, hap.JsonStatusInvalidValueInRequest
		}
		sess.started = true
		sess.start <- cfg.Video
	case rtp.SessionControlCommandTypeEnd:
		s.stop()
	case rtp.SessionControlCommandTypeReconfigure:
		// The hardware encoder has a single fixed profile and bitrate.
	default:
		return nil, hap.JsonStatusInvalidValueInRequest
	}
	return nil, 0
}

func randomSuite() rtp.CryptoSuite {
	key := make([]byte, 16)
	salt := make([]byte, 14)
	rand.Read(key)
	rand.Read(salt)
	return rtp.CryptoSuite{MasterKey: key, MasterSalt: salt}
}

func setup(offer rtp.SetupEndpoints, owner string) (*session, error) {
	addr := offer.ControllerAddr
	peer, err := netip.ParseAddrPort(owner)
	if err != nil {
		return nil, err
	}
	ip, err := netip.ParseAddr(addr.IPAddr)
	if err != nil || ip.WithZone("").Unmap() != peer.Addr().WithZone("").Unmap() ||
		addr.VideoRtpPort == 0 || offer.Video.Type != rtp.CryptoSuite_AES_CM_128_HMAC_SHA1_80 {
		return nil, net.InvalidAddrError("invalid controller endpoint")
	}
	const profile = srtp.ProtectionProfileAes128CmHmacSha1_80
	rx, err := srtp.CreateContext(offer.Video.MasterKey, offer.Video.MasterSalt, profile, srtp.SRTCPReplayProtection(64))
	if err != nil {
		return nil, err
	}
	video := randomSuite()
	tx, err := srtp.CreateContext(video.MasterKey, video.MasterSalt, profile)
	if err != nil {
		return nil, err
	}
	remote := netip.AddrPortFrom(peer.Addr(), addr.VideoRtpPort)
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(remote))
	if err != nil {
		return nil, err
	}
	local := conn.LocalAddr().(*net.UDPAddr)
	var ids [8]byte
	rand.Read(ids[:])
	ssrc := binary.BigEndian.Uint32(ids[:4])
	answer := rtp.SetupEndpointsResponse{
		SessionId: offer.SessionId, Video: video, Audio: randomSuite(),
		SsrcVideo: int32(ssrc), SsrcAudio: int32(binary.BigEndian.Uint32(ids[4:])),
		AccessoryAddr: rtp.Addr{IPVersion: addr.IPVersion, IPAddr: local.IP.String(), VideoRtpPort: uint16(local.Port), AudioRtpPort: uint16(local.Port)},
	}
	return &session{
		id: offer.SessionId, owner: owner, answer: base64.StdEncoding.EncodeToString(encode(answer)),
		conn: conn, ssrc: ssrc, send: tx, receive: rx, start: make(chan selectedVideo, 1),
	}, nil
}
