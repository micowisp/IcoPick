package ui

import "time"

func timeNowStamp() string {
	return time.Now().Format("20060102_150405")
}
