package models

// cuerpo que usan moderacion (usuarios) y el panel (administradores)
type CambioEstado struct {
	Estado string `json:"estado"`
	// lo que escribio el admin al advertir o suspender (puede ir vacio)
	Motivo string `json:"motivo"`
}
