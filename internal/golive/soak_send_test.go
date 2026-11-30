//go:build windows && !no_voice

package golive

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/binary"
	"net"
	"os"
	"runtime"
	"testing"

	"github.com/disgoorg/godave"
	"github.com/thomas-vilte/dave-go/session"
	"github.com/thomas-vilte/mls-go/credentials"
)

func liveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// TestSendSoak drives the sending path (DAVE encryption of pictures and
// sound, packetizing, RTP history, NACKs, sender reports) for many minutes
// of simulated frames and checks the live heap and goroutines stay flat.
func TestSendSoak(t *testing.T) {
	frames := 30 * 60 * 5 // five minutes at 30 FPS
	if os.Getenv("LINKCORD_SOAK") != "" {
		frames *= 6
	}
	dave := session.New(godave.UserID("77"), nil)
	defer dave.Close()
	dave.SetChannelID(987654321)
	dave.OnSelectProtocolAck(1)
	pk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := pk.PublicKey.ECDH()
	key := pub.Bytes()
	pkg := append([]byte{0x40 | byte(len(key)>>8), byte(len(key))}, key...)
	pkg = append(pkg, credentials.NewBasicCredentialFromUint64(1).Marshal()...)
	dave.OnDaveMLSExternalSenderPackage(pkg)
	dave.OnDavePrepareTransition(0, 1)
	if !dave.Ready() {
		t.Fatal("DAVE not ready")
	}
	dave.AssignSsrcToCodec(4241, godave.CodecOpus)

	recv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer recv.Close()
	go func() {
		b := make([]byte, 2048)
		for {
			if _, err := recv.Read(b); err != nil {
				return
			}
		}
	}()
	send, err := net.DialUDP("udp", nil, recv.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	m := &media{conn: send, ssrc: 4242, rtxSSRC: 4243, audioSSRC: 4241, keyframe: make(chan struct{}, 1), closed: make(chan struct{})}
	if err := m.useSecret(modes[0], [32]byte{}); err != nil {
		t.Fatal(err)
	}
	defer m.close()

	pic := func(i int) []byte {
		n := 3000
		typ := byte(0x41)
		if i%900 == 0 {
			n, typ = 60000, 0x65
		}
		b := make([]byte, 4+n)
		copy(b, []byte{0, 0, 0, 1, typ})
		rand.Read(b[5:])
		for j := 5; j < len(b); j++ {
			if b[j] == 0 {
				b[j] = 1
			}
		}
		return b
	}
	nack := func(seq uint16) []byte {
		// RTCP generic NACK, sealed as receiveFeedback expects.
		p := make([]byte, 16)
		p[0], p[1] = 0x81, 205
		binary.BigEndian.PutUint16(p[2:], 3)
		binary.BigEndian.PutUint32(p[8:], m.ssrc)
		binary.BigEndian.PutUint16(p[12:], seq)
		binary.BigEndian.PutUint16(p[14:], 0x0003)
		var nonce [24]byte
		binary.BigEndian.PutUint32(nonce[:], 7)
		sealed := m.aead.Seal(append([]byte(nil), p[:8]...), nonce[:m.aead.NonceSize()], p[8:], p[:8])
		return append(sealed, nonce[:4]...)
	}
	opus := make([]byte, 200)
	out := make([]byte, dave.MaxEncryptedFrameSize(4000))
	g0 := runtime.NumGoroutine()
	var base uint64
	for i := 0; i < frames; i++ {
		f, err := dave.EncryptH264(pic(i))
		if err != nil {
			t.Fatal(err)
		}
		if err := m.sendFrame(f, uint32(i*3000)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			n, err := dave.Encrypt(m.audioSSRC, opus, out)
			if err != nil {
				t.Fatal(err)
			}
			m.sendAudio(out[:n], uint32(i*960), false)
		}
		if i%3 == 0 {
			m.mu.Lock()
			seq := m.seq - 3
			m.mu.Unlock()
			m.receiveFeedback(nack(seq))
		}
		if i%30 == 0 {
			m.sendReport()
		}
		if i == 30*30 {
			base = liveHeap()
		}
		if i > 0 && i%(30*60) == 0 {
			t.Logf("minute %d: live heap %d KB, goroutines %d", i/1800, liveHeap()/1024, runtime.NumGoroutine())
		}
	}
	end := liveHeap()
	t.Logf("live heap after warmup %d KB, at end %d KB; resent %d", base/1024, end/1024, m.resent)
	if end > base+2<<20 {
		t.Errorf("live heap grew from %d KB to %d KB", base/1024, end/1024)
	}
	if g := runtime.NumGoroutine(); g > g0+2 {
		t.Errorf("goroutines grew from %d to %d", g0, g)
	}
}
