// Package web incorpora l'interfaccia compilata (web/dist) nel binario del server.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
