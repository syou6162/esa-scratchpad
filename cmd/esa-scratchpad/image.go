package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/syou6162/esa-go/esa"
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

// UploadFile はパスを開き直す。検査後に元ファイルが変わっても、検査した内容だけを送る。
func stageImage(dir string, index int, path string) (string, error) {
	name := filepath.Base(path)
	want := imageTypes[strings.ToLower(filepath.Ext(name))]
	if want == "" || strings.ContainsAny(name, "\r\n") {
		return "", errors.New("PNG、JPEG、GIF、WebPの画像ファイルを指定してください")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > esa.MaxUploadFileSize {
		return "", fmt.Errorf("空でない通常ファイルを指定してください (上限%d MiB)", esa.MaxUploadFileSize>>20)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	// 別のディレクトリから同名ファイルを添付する場合も元のファイル名を保つ。
	subdir := filepath.Join(dir, strconv.Itoa(index))
	if err := os.Mkdir(subdir, 0700); err != nil {
		return "", err
	}
	dst := filepath.Join(subdir, name)
	out, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(out, io.LimitReader(file, info.Size()+1))
	valid := matchesImageFormat(io.NewSectionReader(out, 0, n), n, want)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return "", err
	}
	if n != info.Size() {
		return "", errors.New("読み込み中に画像サイズが変わりました")
	}
	if !valid {
		return "", errors.New("画像のヘッダーが不正か拡張子と一致しません")
	}
	return dst, nil
}

// URLの丸括弧などをMarkdownの区切りとして解釈させない。既存の%エスケープは保持する。
var imageURLReplacer = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "\\", "%5C")

func appendImages(ctx context.Context, uploader esa.FileUploader, text string, paths []string) (string, error) {
	var body strings.Builder
	if text != "" {
		// 表やHTMLブロックを閉じてから画像の段落を始める。
		body.WriteString(text)
		body.WriteString("\n\n")
	}
	for i, path := range paths {
		raw, err := uploader.UploadFile(ctx, path)
		if err != nil {
			return "", apiError(fmt.Sprintf("画像%dのアップロード", i+1), err)
		}
		// URL自体の妥当性はesa-goが送信前に検査する。
		if !strings.HasPrefix(raw, "https://") {
			return "", fmt.Errorf("画像%dのURLがHTTPSではありません", i+1)
		}
		if i > 0 {
			body.WriteByte('\n')
		}
		fmt.Fprintf(&body, "![画像%d](%s)", i+1, imageURLReplacer.Replace(raw))
	}
	return body.String(), nil
}
