package homekit

import (
	"context"
	"os"

	"github.com/brutella/hap"
	"github.com/brutella/hap/accessory"
	"github.com/brutella/hap/rtp"
	"github.com/brutella/hap/service"
	"github.com/brutella/hap/tlv8"

	"github.com/MR-Addict/pi-cam/internal/config"
)

// Run serves the first configured camera as a standalone HomeKit accessory.
func Run(ctx context.Context, cam config.Camera, pin string) error {
	const storage = "/var/lib/pi-cam/homekit"
	if err := os.MkdirAll(storage, 0700); err != nil {
		return err
	}
	source := "rtsp://127.0.0.1:8554/" + cam.ID
	a := accessory.New(accessory.Info{
		Name: cam.ID, Manufacturer: "MR-Addict", Model: "pi-cam", SerialNumber: cam.ID, Firmware: "1.0.0",
	}, accessory.TypeIPCamera)
	video := videoConfiguration(cam)
	for i := range 2 {
		s := service.NewCameraRTPStreamManagement()
		s.SupportedVideoStreamConfiguration.SetValue(encode(video))
		s.SupportedAudioStreamConfiguration.SetValue(audioConfiguration())
		s.SupportedRTPConfiguration.SetValue(encode(rtp.NewConfiguration(rtp.CryptoSuite_AES_CM_128_HMAC_SHA1_80)))
		bindStream(ctx, s, source, video.Codecs[0].Attributes[0])
		// Home caches video capabilities by service ID. Keep these IDs stable.
		s.Id = uint64(100 + 10*i)
		for j, c := range s.Cs {
			c.Id = s.Id + uint64(j+1)
		}
		a.AddS(s.S)
	}
	srv, err := hap.NewServer(hap.NewFsStore(storage), a)
	if err != nil {
		return err
	}
	srv.Addr = ":51826"
	srv.Pin = pin
	srv.ServeMux().HandleFunc("/resource", snapshotHandler(srv, source))
	return srv.ListenAndServe(ctx)
}

var previews = []rtp.VideoCodecAttributes{
	{Width: 1280, Height: 720, Framerate: 15},
	{Width: 640, Height: 360, Framerate: 30},
	{Width: 320, Height: 240, Framerate: 15},
}

func videoConfiguration(cam config.Camera) rtp.VideoStreamConfiguration {
	codec := rtp.NewH264VideoCodecConfiguration()
	// Main decoders also accept the camera's constrained baseline stream.
	codec.Parameters.Profiles = []rtp.VideoCodecProfile{{Id: rtp.VideoCodecProfileMain}, {Id: rtp.VideoCodecProfileConstrainedBaseline}}
	codec.Attributes = []rtp.VideoCodecAttributes{{Width: uint16(cam.Width), Height: uint16(cam.Height), Framerate: byte(cam.FPS)}}
	for _, a := range previews {
		if cam.Width > int(a.Width) && cam.Height > int(a.Height) && cam.FPS >= int(a.Framerate) {
			codec.Attributes = append(codec.Attributes, a)
		}
	}
	return rtp.VideoStreamConfiguration{Codecs: []rtp.VideoCodecConfiguration{codec}}
}

// Video-only cameras still negotiate Opus. HAP represents 16 and 24 kHz as
// repeated sample-rate tags within one codec, unlike hap's single-rate type.
func audioConfiguration() []byte {
	return []byte{
		1, 19, 1, 1, rtp.AudioCodecType_Opus, 2, 14,
		1, 1, 1, 2, 1, rtp.AudioCodecBitrateVariable,
		3, 1, rtp.AudioCodecSampleRate16Khz, 0, 0, 3, 1, rtp.AudioCodecSampleRate24Khz,
		2, 1, 0, // no comfort noise
	}
}

func encode(v any) []byte {
	b, err := tlv8.Marshal(v)
	if err != nil {
		panic(err) // Only fixed HomeKit TLV structures are encoded here.
	}
	return b
}
