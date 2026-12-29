package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/syou6162/esa-go/esa"
)

type attachmentKind string

const (
	imageAttachment attachmentKind = "画像"
	videoAttachment attachmentKind = "動画"
)

type attachment struct {
	path   string
	kind   attachmentKind
	number int
}

func (a attachment) label() string {
	return fmt.Sprintf("%s%d", a.kind, a.number)
}

func attachmentTypeLabel(items []attachment) string {
	kind := items[0].kind
	for _, item := range items[1:] {
		if item.kind != kind {
			return "添付ファイル"
		}
	}
	return string(kind)
}

var videoExtensions = []string{".mov", ".mp4", ".m4v", ".webm", ".ogv"}

// UploadFile はパスを開き直す。検査後に元ファイルが変わっても、検査した内容だけを送る。
// 動画はTimes Agent Talkと同様に拡張子で判定し、デコードや変換は行わない。
func stageAttachment(dir string, index int, item attachment) (attachment, error) {
	name := filepath.Base(item.path)
	ext := strings.ToLower(filepath.Ext(name))
	wantImage := imageTypes[ext]
	switch item.kind {
	case imageAttachment:
		if wantImage == "" || strings.ContainsAny(name, "\r\n") {
			return attachment{}, errors.New("PNG、JPEG、GIF、WebPの画像ファイルを指定してください")
		}
	case videoAttachment:
		if !slices.Contains(videoExtensions, ext) || strings.ContainsAny(name, "\r\n") {
			return attachment{}, errors.New("MOV、MP4、M4V、WebM、OGVの動画ファイルを指定してください")
		}
	}
	info, err := os.Stat(item.path)
	if err != nil {
		return attachment{}, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > esa.MaxUploadFileSize {
		return attachment{}, fmt.Errorf("空でない通常ファイルを指定してください (上限%d MiB)", esa.MaxUploadFileSize>>20)
	}
	file, err := os.Open(item.path)
	if err != nil {
		return attachment{}, err
	}
	defer file.Close()
	// 別のディレクトリから同名ファイルを添付する場合も元のファイル名を保つ。
	subdir := filepath.Join(dir, strconv.Itoa(index))
	if err := os.Mkdir(subdir, 0700); err != nil {
		return attachment{}, err
	}
	dst := filepath.Join(subdir, name)
	out, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return attachment{}, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(file, info.Size()+1))
	valid := item.kind != imageAttachment || matchesImageFormat(io.NewSectionReader(out, 0, n), n, wantImage)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return attachment{}, err
	}
	if n != info.Size() {
		return attachment{}, fmt.Errorf("読み込み中に%sサイズが変わりました", item.kind)
	}
	if !valid {
		return attachment{}, errors.New("画像のヘッダーが不正か拡張子と一致しません")
	}
	item.path = dst
	return item, nil
}

// URLの丸括弧などをMarkdownの区切りとして解釈させない。既存の%エスケープは保持する。
var markdownURLReplacer = strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "\\", "%5C")

func appendAttachments(ctx context.Context, uploader esa.FileUploader, text string, items []attachment) (string, error) {
	var body strings.Builder
	if text != "" {
		// 表やHTMLブロックを閉じてから添付ファイルの段落を始める。
		body.WriteString(text)
		body.WriteString("\n\n")
	}
	for i, item := range items {
		raw, err := uploader.UploadFile(ctx, item.path)
		if err != nil {
			return "", apiError(item.label()+"のアップロード", err)
		}
		// URL自体の妥当性はesa-goが送信前に検査する。
		if !strings.HasPrefix(raw, "https://") {
			return "", fmt.Errorf("%sのURLがHTTPSではありません", item.label())
		}
		if i > 0 {
			body.WriteByte('\n')
			if item.kind == videoAttachment || items[i-1].kind == videoAttachment {
				body.WriteByte('\n')
			}
		}
		link := markdownURLReplacer.Replace(raw)
		if item.kind == videoAttachment {
			// videoタグがチーム設定で表示されない場合も直接開けるリンクを付ける。
			fmt.Fprintf(&body, `<video controls src="%s" width="100%%"></video>`, html.EscapeString(raw))
			fmt.Fprintf(&body, "\n\n[%s](%s)", item.label(), link)
		} else {
			fmt.Fprintf(&body, "![%s](%s)", item.label(), link)
		}
	}
	return body.String(), nil
}
