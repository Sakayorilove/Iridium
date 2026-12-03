package server

import "github.com/kumoSleeping/iridium/internal/qrcode"

// qrSVG is text as a QR code: an SVG data URL for <img src> (qrcode.SVG).
func qrSVG(text string) (string, error) { return qrcode.SVG(text) }
