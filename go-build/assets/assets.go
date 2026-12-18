package assets

import _ "embed"

//go:embed app.ico
var AppICO []byte

//go:embed app.png
var AppPNG []byte

//go:embed pay/wechat.png
var PayWechat []byte

//go:embed pay/alipay.png
var PayAlipay []byte
