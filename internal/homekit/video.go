package homekit

import (
	"context"
	"errors"
	"log"
	"math"
	"net"
	"syscall"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/gortsplib/v5/pkg/format/rtph264"
	"github.com/bluenviron/gortsplib/v5/pkg/ntp"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

func (s *session) play(ctx context.Context, source string, params videoRTP) error {
	u, err := base.ParseURL(source)
	if err != nil {
		return err
	}
	c := gortsplib.Client{Scheme: u.Scheme, Host: u.Host, Protocol: new(gortsplib.ProtocolTCP)}
	if err := c.Start(); err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, c.Close)
	defer stop()
	desc, _, err := c.Describe(u)
	if err != nil {
		return err
	}
	var codec *format.H264
	media := desc.FindFormat(&codec)
	if media == nil {
		return errors.New("RTSP source has no H.264 track")
	}
	dec, err := codec.CreateDecoder()
	if err != nil {
		return err
	}
	mtu := int(params.MTU)
	if mtu == 0 && s.conn.RemoteAddr().(*net.UDPAddr).IP.To4() == nil {
		mtu = 1228
	} else if mtu == 0 || mtu > 1378 {
		mtu = 1378
	}
	enc := rtph264.Encoder{
		PayloadType: params.PayloadType, SSRC: &s.ssrc, PacketizationMode: 1,
		PayloadMaxSize: mtu - 12 - 10, // RTP header and SRTP authentication tag
	}
	if err := enc.Init(); err != nil {
		return err
	}
	if _, err := c.Setup(desc.BaseURL, media, 0, 0); err != nil {
		return err
	}
	interval := time.Duration(float64(math.Float32frombits(params.Interval)) * float64(time.Second))
	if interval < 100*time.Millisecond || interval > 10*time.Second {
		interval = time.Second
	}
	report := rtcp.SenderReport{SSRC: s.ssrc}
	var nextReport time.Time
	var ready bool
	c.OnPacketRTP(media, codec, func(pkt *rtp.Packet) {
		au, err := dec.Decode(pkt)
		if err != nil {
			return
		}
		if !ready {
			if !h264.IsRandomAccess(au) {
				return
			}
			// Some sources provide parameter sets only in the RTSP description.
			if sps, pps := codec.SafeParams(); sps != nil && pps != nil {
				au = append([][]byte{sps, pps}, au...)
			}
			ready = true
		}
		packets, err := enc.Encode(au)
		if err != nil {
			log.Printf("HomeKit packetization: %v", err)
			s.cancel()
			return
		}
		for _, out := range packets {
			out.Timestamp = pkt.Timestamp
			if err := s.writeRTP(out); err != nil {
				if ctx.Err() == nil {
					log.Printf("HomeKit send video: %v", err)
				}
				s.cancel()
				return
			}
			report.PacketCount++
			report.OctetCount += uint32(len(out.Payload))
		}
		if now := time.Now(); !now.Before(nextReport) {
			report.RTPTime, report.NTPTime = pkt.Timestamp, ntp.Encode(now)
			if err := s.writeReport(&report); err != nil {
				s.cancel()
			}
			nextReport = now.Add(interval)
		}
	})
	if _, err := c.Play(nil); err != nil {
		return err
	}
	go s.watchReceiver()
	return c.Wait()
}

func (s *session) writeRTP(pkt *rtp.Packet) error {
	data, err := pkt.Marshal()
	if err != nil {
		return err
	}
	data, err = s.send.EncryptRTP(nil, data, nil)
	if err != nil {
		return err
	}
	_, err = s.conn.Write(data)
	return err
}

func (s *session) writeReport(report *rtcp.SenderReport) error {
	data, err := report.Marshal()
	if err != nil {
		return err
	}
	data, err = s.send.EncryptRTCP(nil, data, nil)
	if err != nil {
		return err
	}
	_, err = s.conn.Write(data)
	return err
}

// Reclaim the stream when a controller goes away without sending End.
func (s *session) watchReceiver() {
	defer s.cancel()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(30 * time.Second)
	for {
		s.conn.SetReadDeadline(deadline)
		n, err := s.conn.Read(buf)
		if err != nil {
			// Home may stop listening on UDP before sending the End command.
			if !errors.Is(err, net.ErrClosed) && !errors.Is(err, syscall.ECONNREFUSED) {
				log.Printf("HomeKit receiver: %v", err)
			}
			return
		}
		if _, err := s.receive.DecryptRTCP(nil, buf[:n], nil); err == nil {
			deadline = time.Now().Add(30 * time.Second)
		}
	}
}
