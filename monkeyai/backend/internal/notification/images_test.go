package notification

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"net/http/httptest"
	"testing"
)

func TestDecodeNotificationImage(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	valid := b.Bytes()
	if format, err := decodeImage(valid); err != nil || format != "png" {
		t.Fatal(format, err)
	}
	oversized := bytes.Clone(valid)
	binary.BigEndian.PutUint32(oversized[16:20], 10000)
	binary.BigEndian.PutUint32(oversized[20:24], 10000)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
	for name, data := range map[string][]byte{"empty": nil, "html": []byte("<svg></svg>"), "truncated": valid[:len(valid)/2], "bytes": make([]byte, notificationImageLimit+1), "pixels": oversized} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeImage(data); err == nil {
				t.Fatal("accepted invalid image")
			}
		})
	}
}

func TestImageUploadRequiresAdministrator(t *testing.T) {
	s := NewService(nil, "https://notify.example")
	w := httptest.NewRecorder()
	s.uploadImage(w, httptest.NewRequest("POST", "/notifications/images/upload", nil))
	if w.Code != 403 {
		t.Fatal(w.Code, w.Body)
	}
}

func TestImageAddress(t *testing.T) {
	for _, origin := range []string{"", "http://notify.example", "https://user:pass@notify.example"} {
		if _, err := NewService(nil, origin).imageURL("a.png"); err == nil {
			t.Fatal(origin)
		}
	}
	if imageName.MatchString("../image.png") || imageName.MatchString("x.svg") {
		t.Fatal("invalid asset path accepted")
	}
}
