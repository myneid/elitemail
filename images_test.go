package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"testing"
)

func TestImagePasteMIME(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3)))
	d := editor{fields: [4]string{"a@example.org", "", "test", "hi"}}
	d.requestImage()
	frame := "BWImage:" + d.token + ":" + base64.StdEncoding.EncodeToString(b.Bytes())
	d.receiveImage(frame)
	d.receiveImage(frame)
	if len(d.images) != 1 {
		t.Fatal("single-use token")
	}
	out, err := d.encode("me@example.org")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(out.Raw)
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	reader := multipart.NewReader(msg.Body, params["boundary"])
	if _, err = reader.NextPart(); err != nil {
		t.Fatal(err)
	}
	part, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
	if err != nil || !bytes.Equal(data, b.Bytes()) || part.FileName() != "image-1.png" {
		t.Fatal("bad attachment")
	}
}
