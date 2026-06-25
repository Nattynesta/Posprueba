package main

import (
	"encoding/json"
	"net/http"
)

func handleConfigPage(w http.ResponseWriter, r *http.Request) {
	// admin-only
	if !isAdmin(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	render(w, r, "config/panel.html", PageData{Title: "Configuración / Backup", Active: "config", OperacionActiva: getOperacionActiva()})
}
