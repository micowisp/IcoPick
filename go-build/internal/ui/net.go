package ui

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"icopick/internal/engine"
)

var urlRe = regexp.MustCompile(`(?i)^(https?://|www\.)\S+$`)

func isURL(s string) bool { return urlRe.MatchString(s) }

func urlStem(u string) string {
	s := u
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if ext := path.Ext(s); ext != "" {
		s = strings.TrimSuffix(s, ext)
	}
	if s == "" {
		return "image"
	}
	return s
}

func netErrMsg(code uintptr) string {
	switch code {
	case 12002:
		return "下载失败：请求超时"
	case 12006:
		return "下载失败：网络不可用"
	case 12007:
		return "下载失败：域名无法解析"
	case 12029:
		return "下载失败：无法连接服务器"
	case 12175:
		return "下载失败：证书校验或 SSL 失败"
	}
	return fmt.Sprintf("下载失败：网络错误 %d", code)
}

func winhttpCall(p *syscall.LazyProc, args ...uintptr) (uintptr, uintptr) {
	r, _, e := p.Call(args...)
	if r == 0 {
		if errno, ok := e.(syscall.Errno); ok {
			return 0, uintptr(errno)
		}
		return 0, 1
	}
	return r, 0
}

// fetchImageBytes mirrors app.py's WinHTTP downloader.
func fetchImageBytes(rawURL string) ([]byte, error) {
	raw := strings.TrimSpace(rawURL)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") {
		return nil, &engine.ExtractError{Msg: "下载失败：仅支持 http / https 图片地址"}
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	target := u.EscapedPath()
	if target == "" {
		target = "/"
	}
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}

	uaP := u16p(userAgent)
	sess, ec := winhttpCall(pWinHttpOpen, uintptr(unsafe.Pointer(uaP)), 4, 0, 0, 0)
	if sess == 0 {
		sess, ec = winhttpCall(pWinHttpOpen, uintptr(unsafe.Pointer(uaP)), 0, 0, 0, 0)
	}
	if sess == 0 {
		return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
	}
	defer pWinHttpCloseHandle.Call(sess)

	const timeoutMS = 15000
	pWinHttpSetTimeouts.Call(sess, timeoutMS, timeoutMS, timeoutMS, timeoutMS)

	hostP := u16p(host)
	var portNum uint16
	for _, ch := range port {
		portNum = portNum*10 + uint16(ch-'0')
	}
	conn, ec := winhttpCall(pWinHttpConnect, sess, uintptr(unsafe.Pointer(hostP)), uintptr(portNum), 0)
	if conn == 0 {
		return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
	}
	defer pWinHttpCloseHandle.Call(conn)

	verbP := u16p("GET")
	targetP := u16p(target)
	var flags uintptr
	if scheme == "https" {
		flags = 0x00800000 // WINHTTP_FLAG_SECURE
	}
	req, ec := winhttpCall(pWinHttpOpenRequest, conn, uintptr(unsafe.Pointer(verbP)), uintptr(unsafe.Pointer(targetP)), 0, 0, 0, flags)
	if req == 0 {
		return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
	}
	defer pWinHttpCloseHandle.Call(req)

	policy := uint32(2) // WINHTTP_OPTION_REDIRECT_POLICY_ALWAYS
	pWinHttpSetOption.Call(req, 110, uintptr(unsafe.Pointer(&policy)), 4)

	hdrP := u16p("Accept: image/*,*/*;q=0.8\r\n")
	pWinHttpAddRequestHeaders.Call(req, uintptr(unsafe.Pointer(hdrP)), ^uintptr(0), 0x20000000)

	if _, ec := winhttpCall(pWinHttpSendRequest, req, 0, ^uintptr(0), 0, 0, 0, 0); ec != 0 {
		return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
	}
	if _, ec := winhttpCall(pWinHttpReceiveResponse, req, 0); ec != 0 {
		return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
	}

	var status uint32
	var slen uint32 = 4
	if r, _, _ := pWinHttpQueryHeaders.Call(req, 19|0x20000000, 0, uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&slen)), 0); r == 0 {
		return nil, &engine.ExtractError{Msg: "下载失败：无法读取 HTTP 状态"}
	}
	if status != 200 {
		return nil, &engine.ExtractError{Msg: fmt.Sprintf("下载失败：HTTP %d", status)}
	}

	var out []byte
	for {
		var avail uint32
		if _, ec := winhttpCall(pWinHttpQueryDataAvailable, req, uintptr(unsafe.Pointer(&avail))); ec != 0 {
			return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
		}
		if avail == 0 {
			break
		}
		want := avail
		if want > 1<<20 {
			want = 1 << 20
		}
		buf := make([]byte, want)
		var got uint32
		if _, ec := winhttpCall(pWinHttpReadData, req, uintptr(unsafe.Pointer(&buf[0])), uintptr(want), uintptr(unsafe.Pointer(&got))); ec != 0 {
			return nil, &engine.ExtractError{Msg: netErrMsg(ec)}
		}
		if got == 0 {
			break
		}
		out = append(out, buf[:got]...)
		if len(out) > netMaxBytes {
			return nil, &engine.ExtractError{Msg: "下载失败：网络图片超过 24 MB"}
		}
	}
	return out, nil
}
