package controllers

import (
	"sort"
	"strings"
	"time"

	beego "github.com/beego/beego/v2/server/web"

	"xchango_mid/models"
	"xchango_mid/services"
)

type TruequesController struct {
	beego.Controller
}

// GET /api/v1/trueques
func (c *TruequesController) Listar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var todos []models.Trueque
	err := services.NewCrudService().Listar("trueques", &todos)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	mios := []models.Trueque{}
	for _, t := range todos {
		if t.SolicitanteId == sesion.ID || t.PropietarioId == sesion.ID {
			mios = append(mios, t)
		}
	}

	responder(&c.Controller, 200, mios)
}

// POST /api/v1/trueques
func (c *TruequesController) Solicitar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var solicitud models.SolicitudTrueque

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	if !usuarioPuedeActuar(&c.Controller, sesion.ID) {
		return
	}

	if !usuarioVerificado(&c.Controller, sesion.ID) {
		return
	}

	crud := services.NewCrudService()

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", solicitud.PublicacionId, &publicacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if publicacion.UsuarioId == sesion.ID {
		responderError(&c.Controller, 400, "Esta publicación es tuya.")
		return
	}

	if publicacion.Estado != "activa" {
		responderError(&c.Controller, 400, "Esta publicación no está disponible.")
		return
	}

	var dueno models.Usuario
	err = crud.Obtener("usuarios", publicacion.UsuarioId, &dueno)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	if dueno.Estado == "suspendido" {
		responderError(&c.Controller, 400, "Esta publicación no está disponible.")
		return
	}

	var existentes []models.Trueque
	err = crud.Listar("trueques", &existentes)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, t := range existentes {
		abierto := t.Estado == "pendiente" || t.Estado == "aceptado"
		if t.PublicacionId == publicacion.Id && t.SolicitanteId == sesion.ID && abierto {
			responderError(&c.Controller, 409, "Ya tienes una propuesta abierta para esta publicación.")
			return
		}
	}

	// tiene que decir que ofrece a cambio
	ofrece := strings.TrimSpace(solicitud.Ofrece)
	if contarLetras(ofrece) < 3 {
		responderError(&c.Controller, 400, "Escribe qué ofreces a cambio.")
		return
	}
	if contarLetras(ofrece) > 200 {
		responderError(&c.Controller, 400, "Lo que ofreces puede tener máximo 200 caracteres.")
		return
	}

	nuevo := models.Trueque{
		SolicitanteId:  sesion.ID,
		PropietarioId:  publicacion.UsuarioId,
		PublicacionId:  publicacion.Id,
		Ofrece:         ofrece,
		Busca:          publicacion.Titulo,
		Estado:         "pendiente",
		FechaSolicitud: hoy(),
	}

	var creado models.Trueque
	err = crud.Crear("trueques", nuevo, &creado)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	var solicitante models.Usuario
	err = crud.Obtener("usuarios", sesion.ID, &solicitante)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	err = crearNotificacion(
		publicacion.UsuarioId,
		"solicitud",
		"Nueva solicitud de trueque",
		solicitante.Nombre+" "+solicitante.Apellido+" quiere truequear por tu publicación \""+publicacion.Titulo+"\".",
		creado.Id,
	)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 201, creado)
}

// PATCH /api/v1/trueques/:id/aceptar
func (c *TruequesController) Aceptar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if trueque.PropietarioId != sesion.ID {
		responderError(&c.Controller, 403, "Solo el dueño de la publicación puede aceptar.")
		return
	}

	if trueque.Estado != "pendiente" {
		responderError(&c.Controller, 400, "Esta solicitud ya fue respondida.")
		return
	}

	if !usuarioPuedeActuar(&c.Controller, sesion.ID) {
		return
	}

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", trueque.PublicacionId, &publicacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	if publicacion.Estado != "activa" {
		responderError(&c.Controller, 400, "La publicación ya no está disponible.")
		return
	}

	// una publicacion es UN solo producto o servicio,
	// asi que solo puede tener una propuesta aceptada a la vez
	var todos []models.Trueque
	err = crud.Listar("trueques", &todos)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	for _, otro := range todos {
		if otro.PublicacionId == trueque.PublicacionId && otro.Estado == "aceptado" && otro.Id != trueque.Id {
			responderError(&c.Controller, 409, mensajeYaAceptada)
			return
		}
	}

	trueque.Estado = "aceptado"

	// si dos aceptaciones llegan al mismo tiempo, las dos pasan la revision de arriba,
	// pero PostgreSQL tiene un indice unico (ux_trueque_aceptado) y rechaza la segunda con 409
	err = crud.Actualizar("trueques", trueque.Id, trueque, nil)
	if err == services.ErrYaExiste {
		responderError(&c.Controller, 409, mensajeYaAceptada)
		return
	}
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// igual que las otras: dice quien acepto y por que publicacion
	nombreDueno := "El dueño"
	var dueno models.Usuario
	err = crud.Obtener("usuarios", trueque.PropietarioId, &dueno)
	if err == nil {
		nombreDueno = dueno.Nombre + " " + dueno.Apellido
	}

	err = crearNotificacion(
		trueque.SolicitanteId,
		"aceptada",
		"Tu solicitud fue aceptada",
		nombreDueno+" aceptó tu propuesta por \""+publicacion.Titulo+"\". Continúa la negociación por WhatsApp.",
		trueque.Id,
	)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, trueque)
}

// PATCH /api/v1/trueques/:id/rechazar
func (c *TruequesController) Rechazar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if trueque.PropietarioId != sesion.ID {
		responderError(&c.Controller, 403, "Solo el dueño de la publicación puede rechazar.")
		return
	}

	if trueque.Estado != "pendiente" {
		responderError(&c.Controller, 400, "Esta solicitud ya fue respondida.")
		return
	}

	fecha := hoy()
	trueque.Estado = "rechazado"
	trueque.FechaCierre = &fecha

	err := crud.Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	var publicacion models.Publicacion
	titulo := "la publicación"
	if crud.Obtener("publicaciones", trueque.PublicacionId, &publicacion) == nil {
		titulo = publicacion.Titulo
	}

	err = crearNotificacion(
		trueque.SolicitanteId,
		"rechazada",
		"Tu solicitud fue rechazada",
		"Tu propuesta por \""+titulo+"\" fue rechazada.",
		trueque.Id,
	)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, trueque)
}

// PATCH /api/v1/trueques/:id/confirmar
// el dueño de la publicacion es el que finaliza el trueque (con un solo clic queda completado)
// el que propuso, cuando ya esta completado, solo dice que todo salio bien
func (c *TruequesController) Confirmar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if !usuarioPuedeActuar(&c.Controller, sesion.ID) {
		return
	}

	// el que propuso dice que todo salio bien
	if trueque.SolicitanteId == sesion.ID {
		if trueque.Estado != "completado" {
			responderError(&c.Controller, 400, "El dueño de la publicación es quien finaliza el trueque.")
			return
		}
		trueque.ConfirmadoSolicitante = true

		err := crud.Actualizar("trueques", trueque.Id, trueque, nil)
		if err != nil {
			errorCrud(&c.Controller, err)
			return
		}
		responder(&c.Controller, 200, trueque)
		return
	}

	if trueque.PropietarioId != sesion.ID {
		responderError(&c.Controller, 403, "Este trueque no es tuyo.")
		return
	}

	// el dueño finaliza
	if trueque.Estado != "aceptado" {
		responderError(&c.Controller, 400, "Solo se finalizan los trueques aceptados.")
		return
	}

	fecha := hoy()
	trueque.Estado = "completado"
	trueque.FechaCierre = &fecha
	trueque.ConfirmadoPropietario = true

	titulo := trueque.Busca
	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", trueque.PublicacionId, &publicacion)
	if err == nil {
		titulo = publicacion.Titulo
		publicacion.Estado = "finalizada"
		err = crud.Actualizar("publicaciones", publicacion.Id, publicacion, nil)
		if err != nil {
			errorCrud(&c.Controller, err)
			return
		}

		// las demas propuestas por esa publicacion ya no sirven
		err = cancelarTruequesAbiertos(publicacion.Id, trueque.Id, "La publicación \""+publicacion.Titulo+"\" ya se truequeó con otra persona.")
		if err != nil {
			errorCrud(&c.Controller, err)
			return
		}
	}

	err = crud.Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// al otro le llega el aviso para que diga si todo salio bien
	mensaje := "El dueño marcó como finalizado el trueque por \"" + titulo + "\". Entra a Mis trueques y cuéntanos si todo salió bien."
	err = crearNotificacion(trueque.SolicitanteId, "aceptada", "Tu trueque se finalizó", mensaje, trueque.Id)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, trueque)
}

// PATCH /api/v1/trueques/:id/problema
// el que propuso avisa que algo salio mal y le llega a los moderadores.
// se puede cuando el dueño ya finalizo, o si pasan 7 dias y el dueño no lo finaliza
func (c *TruequesController) Problema() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var solicitud models.SolicitudProblema

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if trueque.SolicitanteId != sesion.ID {
		responderError(&c.Controller, 403, "Solo quien propuso el trueque puede reportar un problema.")
		return
	}

	detalle := strings.TrimSpace(solicitud.Detalle)
	if contarLetras(detalle) < 10 {
		responderError(&c.Controller, 400, "Cuéntale al moderador un poco más de lo que pasó.")
		return
	}
	if contarLetras(detalle) > 150 {
		responderError(&c.Controller, 400, "Puedes escribir máximo 150 caracteres.")
		return
	}

	if trueque.ConfirmadoSolicitante {
		responderError(&c.Controller, 400, "Ya respondiste por este trueque.")
		return
	}

	permitido := false
	if trueque.Estado == "completado" {
		permitido = true
	}
	if trueque.Estado == "aceptado" && pasaronSieteDias(trueque.FechaSolicitud) {
		permitido = true
	}
	if !permitido {
		responderError(&c.Controller, 400, "Puedes reportar un problema cuando el dueño finalice el trueque o si pasan 7 días sin que lo haga.")
		return
	}

	crud := services.NewCrudService()

	// ya respondio, asi no lo vuelve a mandar
	trueque.ConfirmadoSolicitante = true
	err := crud.Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	nombre := "Un usuario"
	var usuario models.Usuario
	err = crud.Obtener("usuarios", sesion.ID, &usuario)
	if err == nil {
		nombre = usuario.Nombre + " " + usuario.Apellido
	}

	titulo := trueque.Busca
	var publicacion models.Publicacion
	err = crud.Obtener("publicaciones", trueque.PublicacionId, &publicacion)
	if err == nil {
		titulo = publicacion.Titulo
	}

	// el id va al inicio entre [] para que el panel sepa que trueque cancelar
	mensaje := "[" + trueque.Id + "] " + nombre + " tuvo un problema con \"" + titulo + "\": " + detalle
	letras := []rune(mensaje)
	if len(letras) > 255 {
		mensaje = string(letras[:255])
	}
	crearAlerta("moderacion", TituloProblemaTrueque, mensaje, "alta")

	responder(&c.Controller, 200, trueque)
}

const TituloProblemaTrueque = "Problema con un trueque"

// true si desde la fecha ya pasaron 7 dias
func pasaronSieteDias(fecha string) bool {
	inicio := leerFecha(fecha)
	if inicio.IsZero() {
		return false
	}
	return time.Since(inicio) >= 7*24*time.Hour
}

// PATCH /api/v1/trueques/:id/calificar
func (c *TruequesController) Calificar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var calificacion models.Calificacion

	if !leerCuerpo(&c.Controller, &calificacion) {
		return
	}

	if calificacion.Nota < 1 || calificacion.Nota > 5 {
		responderError(&c.Controller, 400, "La nota debe ser de 1 a 5.")
		return
	}

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	if trueque.Estado != "completado" {
		responderError(&c.Controller, 400, "Solo se califican los trueques completados.")
		return
	}

	nota := calificacion.Nota

	if trueque.SolicitanteId == sesion.ID {
		trueque.CalificacionSolicitante = &nota
	} else if trueque.PropietarioId == sesion.ID {
		trueque.CalificacionPropietario = &nota
	} else {
		responderError(&c.Controller, 403, "Este trueque no es tuyo.")
		return
	}

	err := services.NewCrudService().Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, trueque)
}

// GET /api/v1/notificaciones
func (c *TruequesController) Notificaciones() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var todas []models.Notificacion
	err := services.NewCrudService().Listar("notificaciones", &todas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	mias := []models.Notificacion{}
	for _, n := range todas {
		if n.UsuarioId == sesion.ID {
			mias = append(mias, n)
		}
	}

	// las mas nuevas primero
	sort.Slice(mias, func(i, j int) bool {
		return mias[i].Fecha > mias[j].Fecha
	})

	responder(&c.Controller, 200, mias)
}

// PATCH /api/v1/notificaciones/:id/leida
func (c *TruequesController) MarcarLeida() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	var notificacion models.Notificacion
	err := crud.Obtener("notificaciones", c.Ctx.Input.Param(":id"), &notificacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if notificacion.UsuarioId != sesion.ID {
		responderError(&c.Controller, 403, "Esta notificación no es tuya.")
		return
	}

	notificacion.Leida = true

	err = crud.Actualizar("notificaciones", notificacion.Id, notificacion, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responderVacio(&c.Controller)
}

// PATCH /api/v1/notificaciones/leidas
func (c *TruequesController) MarcarTodasLeidas() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	var todas []models.Notificacion
	err := crud.Listar("notificaciones", &todas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, n := range todas {
		if n.UsuarioId == sesion.ID && !n.Leida {
			n.Leida = true
			err = crud.Actualizar("notificaciones", n.Id, n, nil)
			if err != nil {
				errorCrud(&c.Controller, err)
				return
			}
		}
	}

	responderVacio(&c.Controller)
}

func buscarTrueque(c *beego.Controller, id string) (models.Trueque, bool) {
	var trueque models.Trueque

	err := services.NewCrudService().Obtener("trueques", id, &trueque)
	if err != nil {
		errorCrud(c, err)
		return trueque, false
	}

	return trueque, true
}

func crearNotificacion(usuarioId string, tipo string, titulo string, mensaje string, referenciaId string) error {
	nueva := models.Notificacion{
		UsuarioId: usuarioId,
		Tipo:      tipo,
		Titulo:    titulo,
		Mensaje:   mensaje,
		Leida:     false,
		Fecha:     ahora(),
	}

	// las notificaciones de documentos no tienen trueque
	if referenciaId != "" {
		nueva.ReferenciaId = &referenciaId
	}

	return services.NewCrudService().Crear("notificaciones", nueva, nil)
}

// cancela las propuestas pendientes o aceptadas de una publicacion
// y le avisa a cada solicitante. exceptoId es el trueque que no se toca
func cancelarTruequesAbiertos(publicacionId string, exceptoId string, mensaje string) error {
	crud := services.NewCrudService()

	var trueques []models.Trueque
	err := crud.Listar("trueques", &trueques)
	if err != nil {
		return err
	}

	for _, t := range trueques {
		abierto := t.Estado == "pendiente" || t.Estado == "aceptado"
		if t.PublicacionId != publicacionId || t.Id == exceptoId || !abierto {
			continue
		}

		fecha := hoy()
		t.Estado = "cancelado"
		t.FechaCierre = &fecha
		err = crud.Actualizar("trueques", t.Id, t, nil)
		if err != nil {
			return err
		}

		err = crearNotificacion(t.SolicitanteId, "rechazada", "Tu propuesta se canceló", mensaje, t.Id)
		if err != nil {
			return err
		}
	}

	return nil
}

// GET /api/v1/trueques/:id/contacto
// solo las dos personas del trueque, y solo si ya fue aceptado o completado
func (c *TruequesController) Contacto() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	// el telefono que se entrega es el de la otra persona
	otro := ""
	if trueque.SolicitanteId == sesion.ID {
		otro = trueque.PropietarioId
	} else if trueque.PropietarioId == sesion.ID {
		otro = trueque.SolicitanteId
	} else {
		responderError(&c.Controller, 403, "Este trueque no es tuyo.")
		return
	}

	if trueque.Estado != "aceptado" && trueque.Estado != "completado" {
		responderError(&c.Controller, 400, "El contacto se comparte cuando el trueque es aceptado.")
		return
	}

	var persona models.Usuario
	err := services.NewCrudService().Obtener("usuarios", otro, &persona)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, models.Contacto{Nombre: persona.Nombre + " " + persona.Apellido, Telefono: persona.Telefono})
}

const mensajeYaAceptada = "Ya aceptaste otra propuesta por esta publicación. Termina o cancela ese trueque primero."

// PATCH /api/v1/trueques/:id/cancelar
// como ahora solo se puede aceptar una propuesta, si ese trueque no se da
// cualquiera de las dos personas lo puede cancelar, y la publicacion queda libre
// para aceptar otra propuesta (usa el estado "cancelado" que ya existia)
func (c *TruequesController) Cancelar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	trueque, valido := buscarTrueque(&c.Controller, c.Ctx.Input.Param(":id"))
	if !valido {
		return
	}

	otro := ""
	if trueque.SolicitanteId == sesion.ID {
		otro = trueque.PropietarioId
	} else if trueque.PropietarioId == sesion.ID {
		otro = trueque.SolicitanteId
	} else {
		responderError(&c.Controller, 403, "Este trueque no es tuyo.")
		return
	}

	if trueque.Estado != "aceptado" {
		responderError(&c.Controller, 400, "Solo se pueden cancelar los trueques aceptados.")
		return
	}

	fecha := hoy()
	trueque.Estado = "cancelado"
	trueque.FechaCierre = &fecha
	trueque.ConfirmadoSolicitante = false
	trueque.ConfirmadoPropietario = false

	err := services.NewCrudService().Actualizar("trueques", trueque.Id, trueque, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	err = crearNotificacion(otro, "rechazada", "Un trueque se canceló", "El trueque por \""+trueque.Busca+"\" se canceló.", trueque.Id)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responder(&c.Controller, 200, trueque)
}
