package controllers

import (
	"math"
	"net/mail"
	"sort"
	"strings"
	"time"

	beego "github.com/beego/beego/v2/server/web"
	"golang.org/x/crypto/bcrypt"

	"xchango_mid/models"
	"xchango_mid/services"
)

// Administra las metricas del historial, alertas y metricas del panel
type PanelController struct {
	beego.Controller
}

func comparar(actual int, anterior int) models.Comparativa {
	porcentaje := 0.0

	if anterior > 0 {
		porcentaje = math.Round(float64(actual-anterior)/float64(anterior)*1000) / 10
	} else if actual > 0 {
		porcentaje = 100
	}

	return models.Comparativa{Actual: actual, Anterior: anterior, Porcentaje: porcentaje}
}

// GET /api/v1/admin/admins
func (c *PanelController) Admins() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	var admins []models.AdminUsuario
	err := services.NewCrudService().Listar("admins", &admins)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// nunca se manda la contraseña
	for i := range admins {
		admins[i].Password = ""
	}

	responder(&c.Controller, 200, admins)
}

// crea un nuevo administrador o moderador
func (c *PanelController) CrearAdmin() {
	_, ok := exigirAdmin(&c.Controller, true)
	if !ok {
		return
	}

	var nuevo models.AdminUsuario

	if !leerCuerpo(&c.Controller, &nuevo) {
		return
	}

	nuevo.Nombre = strings.TrimSpace(nuevo.Nombre)
	nuevo.Email = strings.ToLower(strings.TrimSpace(nuevo.Email))

	if nuevo.Nombre == "" {
		responderError(&c.Controller, 400, "El nombre es obligatorio.")
		return
	}

	_, err := mail.ParseAddress(nuevo.Email)
	if err != nil {
		responderError(&c.Controller, 400, "El correo no tiene un formato válido.")
		return
	}

	if len(nuevo.Password) < 8 {
		responderError(&c.Controller, 400, "La contraseña debe tener al menos 8 caracteres.")
		return
	}

	if nuevo.Rol != "admin" && nuevo.Rol != "moderador" {
		responderError(&c.Controller, 400, "El rol debe ser admin o moderador.")
		return
	}

	if nuevo.Estado != "activo" && nuevo.Estado != "inactivo" {
		nuevo.Estado = "activo"
	}

	crud := services.NewCrudService()

	var admins []models.AdminUsuario
	err = crud.Listar("admins", &admins)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, a := range admins {
		if strings.ToLower(a.Email) == nuevo.Email {
			responderError(&c.Controller, 409, "Ya existe un usuario interno con ese correo.")
			return
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(nuevo.Password), bcrypt.DefaultCost)
	if err != nil {
		responderError(&c.Controller, 500, "No se pudo cifrar la contraseña.")
		return
	}

	nuevo.Password = string(hash)
	// sin foto, en el panel se muestra la inicial del nombre
	nuevo.Avatar = ""
	nuevo.UltimoAcceso = ahora()

	var creado models.AdminUsuario
	err = crud.Crear("admins", nuevo, &creado)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	creado.Password = ""

	responder(&c.Controller, 201, creado)
}

// aqui se cambia si un admin queda activo o inactivo
func (c *PanelController) EstadoAdmin() {
	claims, ok := exigirAdmin(&c.Controller, true)
	if !ok {
		return
	}

	var cambio models.CambioEstado

	if !leerCuerpo(&c.Controller, &cambio) {
		return
	}

	if cambio.Estado != "activo" && cambio.Estado != "inactivo" {
		responderError(&c.Controller, 400, "El estado debe ser activo o inactivo.")
		return
	}

	id := c.Ctx.Input.Param(":id")

	if id == claims.ID {
		responderError(&c.Controller, 400, "No puedes cambiar el estado de tu propia cuenta.")
		return
	}

	crud := services.NewCrudService()

	var admin models.AdminUsuario
	err := crud.Obtener("admins", id, &admin)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	admin.Estado = cambio.Estado

	err = crud.Actualizar("admins", id, admin, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responderVacio(&c.Controller)
}

// borrar un admin del panel
func (c *PanelController) EliminarAdmin() {
	claims, ok := exigirAdmin(&c.Controller, true)
	if !ok {
		return
	}

	id := c.Ctx.Input.Param(":id")

	if id == claims.ID {
		responderError(&c.Controller, 400, "No puedes eliminar tu propia cuenta.")
		return
	}

	err := services.NewCrudService().Borrar("admins", id)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responderVacio(&c.Controller)
}

// ver todo lo que han hecho los admins
func (c *PanelController) Historial() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	var acciones []models.AccionAdmin
	err := services.NewCrudService().Listar("historial-acciones", &acciones)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, acciones)
}

// guardar una accion nueva en el historial
func (c *PanelController) RegistrarAccion() {
	claims, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	var accion models.AccionAdmin

	if !leerCuerpo(&c.Controller, &accion) {
		return
	}

	if strings.TrimSpace(accion.Accion) == "" {
		responderError(&c.Controller, 400, "La acción es obligatoria.")
		return
	}

	// el admin sale del token, no de lo que mande el cliente
	accion.Id = ""
	accion.AdminId = claims.ID
	accion.Fecha = ahora()

	var creada models.AccionAdmin
	err := services.NewCrudService().Crear("historial-acciones", accion, &creada)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 201, creada)
}

// ver las alertas del panel
func (c *PanelController) Alertas() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	var alertas []models.Alerta
	err := services.NewCrudService().Listar("alertas", &alertas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// la alerta mas nueva sale de primero
	sort.Slice(alertas, func(i, j int) bool {
		return leerFecha(alertas[i].Fecha).After(leerFecha(alertas[j].Fecha))
	})

	responder(&c.Controller, 200, alertas)
}

// marcar una sola alerta como leida
func (c *PanelController) AlertaLeida() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	crud := services.NewCrudService()

	var alerta models.Alerta
	err := crud.Obtener("alertas", c.Ctx.Input.Param(":id"), &alerta)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	alerta.Leida = true

	err = crud.Actualizar("alertas", alerta.Id, alerta, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responderVacio(&c.Controller)
}

// marcar todas las alertas como leidas de una vez
func (c *PanelController) TodasLeidas() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	crud := services.NewCrudService()

	var alertas []models.Alerta
	err := crud.Listar("alertas", &alertas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, a := range alertas {
		if !a.Leida {
			a.Leida = true
			err = crud.Actualizar("alertas", a.Id, a, nil)
			if err != nil {
				errorCrud(&c.Controller, err)
				return
			}
		}
	}

	responderVacio(&c.Controller)
}

// todos los numeros y graficas del dashboard
func (c *PanelController) Metricas() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	crud := services.NewCrudService()

	var usuarios []models.Usuario
	var publicaciones []models.Publicacion
	var trueques []models.Trueque
	var reportes []models.Reporte
	var categorias []models.Categoria

	err := crud.Listar("usuarios", &usuarios)
	if err == nil {
		err = crud.Listar("publicaciones", &publicaciones)
	}
	if err == nil {
		err = crud.Listar("trueques", &trueques)
	}
	if err == nil {
		err = crud.Listar("reportes", &reportes)
	}
	if err == nil {
		err = crud.Listar("categorias", &categorias)
	}
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	var metricas models.Metricas

	// ---------- totales ----------
	metricas.Resumen.Usuarios = len(usuarios)
	for _, u := range usuarios {
		if u.Estado == "suspendido" {
			metricas.Resumen.UsuariosSuspendidos++
		}
	}
	for _, p := range publicaciones {
		if p.Estado != "eliminada" {
			metricas.Resumen.Publicaciones++
		}
	}
	for _, t := range trueques {
		if t.Estado == "completado" {
			metricas.Resumen.Intercambios++
		}
	}
	// se cuentan publicaciones, no reportes (una publicacion puede tener varios reportes)
	reportadas := map[string]bool{}
	for _, r := range reportes {
		if r.Estado == "pendiente" {
			reportadas[r.PublicacionId] = true
		}
	}
	metricas.Resumen.PublicacionesReportadas = len(reportadas)

	ahoraMismo := time.Now()
	esteMes := time.Date(ahoraMismo.Year(), ahoraMismo.Month(), 1, 0, 0, 0, 0, time.UTC)

	// usuarios activos: los que no estan suspendidos y este mes se registraron,
	// publicaron o participaron en un trueque
	conActividad := map[string]bool{}
	inicioActividad := esteMes
	finActividad := esteMes.AddDate(0, 1, 0)
	for _, u := range usuarios {
		if enRango(u.FechaRegistro, inicioActividad, finActividad) {
			conActividad[u.Id] = true
		}
	}
	for _, p := range publicaciones {
		if enRango(p.FechaCreacion, inicioActividad, finActividad) {
			conActividad[p.UsuarioId] = true
		}
	}
	for _, t := range trueques {
		if enRango(t.FechaSolicitud, inicioActividad, finActividad) {
			conActividad[t.SolicitanteId] = true
			conActividad[t.PropietarioId] = true
		}
	}
	for _, u := range usuarios {
		if u.Estado != "suspendido" && conActividad[u.Id] {
			metricas.Resumen.UsuariosActivos++
		}
	}

	// ---------- se compara el mes anterior  ----------
	mesAnterior := esteMes.AddDate(0, -1, 0)
	finMes := esteMes.AddDate(0, 1, 0)

	usuariosHastaHoy := 0
	usuariosHastaAnterior := 0
	nuevosActual := 0
	nuevosAnterior := 0
	for _, u := range usuarios {
		fecha := leerFecha(u.FechaRegistro)
		if fecha.Before(finMes) {
			usuariosHastaHoy++
		}
		if fecha.Before(esteMes) {
			usuariosHastaAnterior++
		}
		if enRango(u.FechaRegistro, esteMes, finMes) {
			nuevosActual++
		}
		if enRango(u.FechaRegistro, mesAnterior, esteMes) {
			nuevosAnterior++
		}
	}

	publicacionesActual := 0
	publicacionesAnterior := 0
	for _, p := range publicaciones {
		if enRango(p.FechaCreacion, esteMes, finMes) {
			publicacionesActual++
		}
		if enRango(p.FechaCreacion, mesAnterior, esteMes) {
			publicacionesAnterior++
		}
	}

	intercambiosActual := 0
	intercambiosAnterior := 0
	for _, t := range trueques {
		if t.Estado == "completado" && t.FechaCierre != nil {
			if enRango(*t.FechaCierre, esteMes, finMes) {
				intercambiosActual++
			}
			if enRango(*t.FechaCierre, mesAnterior, esteMes) {
				intercambiosAnterior++
			}
		}
	}

	reportesActual := 0
	reportesAnterior := 0
	for _, r := range reportes {
		if enRango(r.Fecha, esteMes, finMes) {
			reportesActual++
		}
		if enRango(r.Fecha, mesAnterior, esteMes) {
			reportesAnterior++
		}
	}

	metricas.Comparativas = map[string]models.Comparativa{
		"usuarios":       comparar(usuariosHastaHoy, usuariosHastaAnterior),
		"usuariosNuevos": comparar(nuevosActual, nuevosAnterior),
		"publicaciones":  comparar(publicacionesActual, publicacionesAnterior),
		"intercambios":   comparar(intercambiosActual, intercambiosAnterior),
		"reportes":       comparar(reportesActual, reportesAnterior),
	}

	// ---------- por categoria ----------
	metricas.PublicacionesPorCategoria = []models.Punto{}
	metricas.CrecimientoCategorias = []models.Punto{}

	hace30Dias := ahoraMismo.AddDate(0, 0, -30)

	for _, cat := range categorias {
		total := 0
		nuevas := 0

		for _, p := range publicaciones {
			if p.CategoriaId == cat.Id && p.Estado != "eliminada" {
				total++
				if leerFecha(p.FechaCreacion).After(hace30Dias) {
					nuevas++
				}
			}
		}

		metricas.PublicacionesPorCategoria = append(metricas.PublicacionesPorCategoria, models.Punto{Label: cat.Nombre, Valor: total})
		metricas.CrecimientoCategorias = append(metricas.CrecimientoCategorias, models.Punto{Label: cat.Nombre, Valor: nuevas})
	}

	// ---------- por municipio ----------
	conteo := map[string]int{}
	for _, p := range publicaciones {
		if p.Estado != "eliminada" && p.Municipio != "" {
			conteo[p.Municipio]++
		}
	}

	metricas.ActividadPorUbicacion = []models.Punto{}
	for municipio, total := range conteo {
		metricas.ActividadPorUbicacion = append(metricas.ActividadPorUbicacion, models.Punto{Label: municipio, Valor: total})
	}

	// ---------- por mes (los ultimos 8) ----------
	nombresMes := []string{"Ene", "Feb", "Mar", "Abr", "May", "Jun", "Jul", "Ago", "Sep", "Oct", "Nov", "Dic"}

	metricas.ActividadMensual = []models.Punto{}
	metricas.IntercambiosPorMes = []models.Punto{}

	for i := 7; i >= 0; i-- {
		inicio := esteMes.AddDate(0, -i, 0)
		fin := inicio.AddDate(0, 1, 0)

		actividad := 0
		for _, u := range usuarios {
			if enRango(u.FechaRegistro, inicio, fin) {
				actividad++
			}
		}
		for _, p := range publicaciones {
			if enRango(p.FechaCreacion, inicio, fin) {
				actividad++
			}
		}
		for _, t := range trueques {
			if enRango(t.FechaSolicitud, inicio, fin) {
				actividad++
			}
		}

		cerrados := 0
		for _, t := range trueques {
			if t.Estado == "completado" && t.FechaCierre != nil && enRango(*t.FechaCierre, inicio, fin) {
				cerrados++
			}
		}

		nombre := nombresMes[inicio.Month()-1]
		metricas.ActividadMensual = append(metricas.ActividadMensual, models.Punto{Label: nombre, Valor: actividad})
		metricas.IntercambiosPorMes = append(metricas.IntercambiosPorMes, models.Punto{Label: nombre, Valor: cerrados})
	}

	responder(&c.Controller, 200, metricas)
}

func enRango(texto string, desde time.Time, hasta time.Time) bool {
	fecha := leerFecha(texto)
	if fecha.IsZero() {
		return false
	}
	return !fecha.Before(desde) && fecha.Before(hasta)
}

// PATCH /api/v1/admin/trueques/:id/cancelar
// cuando alguien reporta un problema con un trueque, el moderador lo puede cancelar
// y la publicacion vuelve a quedar activa
func (c *PanelController) CancelarTrueque() {
	_, ok := exigirAdmin(&c.Controller, false)
	if !ok {
		return
	}

	crud := services.NewCrudService()

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if trueque.Estado != "aceptado" && trueque.Estado != "completado" {
		responderError(&c.Controller, 400, "Ese trueque ya estaba cerrado.")
		return
	}

	estabaCompletado := trueque.Estado == "completado"

	fecha := hoy()
	trueque.Estado = "cancelado"
	trueque.FechaCierre = &fecha

	err := crud.Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// si ya se habia finalizado, la publicacion vuelve a estar disponible
	if estabaCompletado {
		var publicacion models.Publicacion
		err = crud.Obtener("publicaciones", trueque.PublicacionId, &publicacion)
		if err == nil && publicacion.Estado == "finalizada" {
			publicacion.Estado = "activa"
			err = crud.Actualizar("publicaciones", publicacion.Id, publicacion, nil)
			if err != nil {
				errorCrud(&c.Controller, err)
				return
			}
		}
	}

	mensaje := "Revisamos el problema del trueque por \"" + trueque.Busca + "\" y lo cancelamos."
	crearNotificacion(trueque.SolicitanteId, "rechazada", "Un moderador canceló tu trueque", mensaje, trueque.Id)
	crearNotificacion(trueque.PropietarioId, "rechazada", "Un moderador canceló tu trueque", mensaje, trueque.Id)

	responderVacio(&c.Controller)
}
