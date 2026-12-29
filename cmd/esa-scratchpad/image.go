package main

import (
	"bufio"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
)

var imageTypes = map[string]string{
	".png": "png", ".jpg": "jpeg", ".jpeg": "jpeg",
	".gif": "gif", ".webp": "webp",
}

// ピクセル全体を展開せず、画像ヘッダーと拡張子が合っているかを確認する。
func matchesImageFormat(r io.Reader, size int64, want string) bool {
	if want == "webp" {
		var h [12]byte
		_, err := io.ReadFull(r, h[:])
		return err == nil && string(h[:4]) == "RIFF" && string(h[8:]) == "WEBP" &&
			int64(binary.LittleEndian.Uint32(h[4:]))+8 == size &&
			validWebPChunks(bufio.NewReader(r), size-12, false)
	}
	_, format, err := image.DecodeConfig(r)
	return err == nil && format == want
}

// VP8Xはメタデータだけなので、静止画または各ANMF内に画像データが必要。
// https://developers.google.com/speed/webp/docs/riff_container
func validWebPChunks(r *bufio.Reader, remaining int64, inFrame bool) bool {
	const frameHeaderSize = 16 // ANMF。ここで確認するヘッダーのうち最長。
	var animated, hasANIM, hasImage bool
	var h [8]byte
	for first := true; remaining > 0; first = false {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return false
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		padded := n + n%2
		remaining -= 8 + padded
		if remaining < 0 {
			return false
		}
		data, err := r.Peek(int(min(n, frameHeaderSize)))
		if err != nil {
			return false
		}
		switch string(h[:4]) {
		case "VP8 ":
			// キーフレームの開始コードと幅・高さ (各14ビット)。
			if animated || hasImage || n <= 10 || data[0]&1 != 0 || string(data[3:6]) != "\x9d\x01\x2a" ||
				binary.LittleEndian.Uint16(data[6:])&0x3fff == 0 || binary.LittleEndian.Uint16(data[8:])&0x3fff == 0 {
				return false
			}
			hasImage = true
		case "VP8L":
			// 可逆圧縮のシグネチャとバージョン (上位3ビットは0)。
			if animated || hasImage || n <= 5 || data[0] != 0x2f || data[4]&0xe0 != 0 {
				return false
			}
			hasImage = true
		case "VP8X":
			if inFrame || !first || n != 10 {
				return false
			}
			animated = data[0]&2 != 0
		case "ANIM":
			if !animated || hasANIM || n != 6 {
				return false
			}
			hasANIM = true
		case "ANMF":
			if !hasANIM || len(data) != frameHeaderSize {
				return false
			}
			if _, err := r.Discard(frameHeaderSize); err != nil || !validWebPChunks(r, n-frameHeaderSize, true) {
				return false
			}
			hasImage = true
			continue
		default:
			if first && !inFrame {
				return false
			}
		}
		if _, err := r.Discard(int(padded)); err != nil {
			return false
		}
	}
	return hasImage
}
