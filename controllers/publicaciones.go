package controllers

import (
	"errors"
	"strings"
	"unicode/utf8"

	beego "github.com/beego/beego/v2/server/web"

	"xchango_mid/models"
	"xchango_mid/services"
)

type PublicacionesController struct {
	beego.Controller
}

// GET/api/v1/categorias
func (c *PublicacionesController) Categorias() {
	var categorias []models.Categoria

	err := services.NewCrudService().Listar("categorias", &categorias)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responder(&c.Controller, 200, categorias)
}

// GET/api/v1/avisos-ubicacion
func (c *PublicacionesController) Avisos() {
	var avisos []models.AvisoUbicacion

	err := services.NewCrudService().Listar("avisos-ubicacion", &avisos)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responder(&c.Controller, 200, avisos)
}

// GET/api/v1/publicaciones
func (c *PublicacionesController) Listar() {
	var todas []models.Publicacion

	err := services.NewCrudService().Listar("publicaciones", &todas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	visibles := []models.Publicacion{}
	for _, p := range todas {
		if p.Estado != "eliminada" {
			visibles = append(visibles, p)
		}
	}
	responder(&c.Controller, 200, visibles)
}

// GET/api/v1/publicaciones/mias (solo las publicaciones del usuario con sesion, activas y pausadas)
func (c *PublicacionesController) Mias() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var todas []models.Publicacion

	err := services.NewCrudService().Listar("publicaciones", &todas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	mias := []models.Publicacion{}
	for _, p := range todas {
		if p.UsuarioId == sesion.ID && p.Estado != "eliminada" {
			mias = append(mias, p)
		}
	}
	responder(&c.Controller, 200, mias)
}

// POST/api/v1/publicaciones
func (c *PublicacionesController) Crear() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var datos models.DatosPublicacion

	if !leerCuerpo(&c.Controller, &datos) {
		return
	}

	mensaje := validarPublicacion(datos)
	if mensaje != "" {
		responderError(&c.Controller, 400, mensaje)
		return
	}

	// toda publicacion nueva debe tener por lo menos una foto
	if len(datos.Imagenes) == 0 {
		responderError(&c.Controller, 400, "Sube por lo menos una foto de lo que vas a intercambiar.")
		return
	}

	if !usuarioPuedeActuar(&c.Controller, sesion.ID) {
		return
	}

	// si en el formulario la dejo pausada se guarda pausada (antes siempre quedaba activa)
	estado := "activa"
	if datos.Estado == "pausada" {
		estado = "pausada"
	}

	if estado == "activa" && !puedeTenerOtraActiva(&c.Controller, sesion.ID) {
		return
	}

	nueva := models.Publicacion{
		UsuarioId:         sesion.ID,
		Estado:            estado,
		Vistas:            0,
		FechaCreacion:     hoy(),
		FechaModificacion: hoy(),
	}
	armarPublicacion(&nueva, datos)

	var creada models.Publicacion
	err := services.NewCrudService().Crear("publicaciones", nueva, &creada)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responder(&c.Controller, 201, creada)
}

// PUT/api/v1/publicaciones/:id
func (c *PublicacionesController) Actualizar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	id := c.Ctx.Input.Param(":id")

	var datos models.DatosPublicacion

	if !leerCuerpo(&c.Controller, &datos) {
		return
	}

	mensaje := validarPublicacion(datos)
	if mensaje != "" {
		responderError(&c.Controller, 400, mensaje)
		return
	}

	crud := services.NewCrudService()

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", id, &publicacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if publicacion.UsuarioId != sesion.ID {
		responderError(&c.Controller, 403, "Esta publicacion no es tuya.")
		return
	}

	//Si no mandan fotos nuevas se quedan las que ya tenian
	if len(datos.Imagenes) == 0 {
		datos.Imagenes = publicacion.Imagenes
	}

	armarPublicacion(&publicacion, datos)
	publicacion.FechaModificacion = hoy()

	err = crud.Actualizar("publicaciones", id, publicacion, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responder(&c.Controller, 200, publicacion)
}

// DELETE/api/v1/publicaciones/:id
func (c *PublicacionesController) Eliminar() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	id := c.Ctx.Input.Param(":id")
	crud := services.NewCrudService()

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", id, &publicacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if publicacion.UsuarioId != sesion.ID {
		responderError(&c.Controller, 403, "Esta publicacion no es tuya.")
		return
	}

	//no se borra, solo cambia de estado
	publicacion.Estado = "eliminada"

	err = crud.Actualizar("publicaciones", id, publicacion, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// si tenia propuestas abiertas se cancelan
	err = cancelarTruequesAbiertos(id, "", "La publicación \""+publicacion.Titulo+"\" fue eliminada por su dueño.")
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responderVacio(&c.Controller)
}

// PATCH/api/v1/publicaciones/:id/estado
func (c *PublicacionesController) CambiarEstado() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	id := c.Ctx.Input.Param(":id")
	crud := services.NewCrudService()

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", id, &publicacion)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if publicacion.UsuarioId != sesion.ID {
		responderError(&c.Controller, 403, "Esta publicacion no es tuya.")
		return
	}

	if publicacion.Estado == "activa" && tieneTruequeAceptado(id) {
		responderError(&c.Controller, 400, "No puedes pausarla mientras tengas un trueque aceptado por ella.")
		return
	}

	if publicacion.Estado == "activa" {
		publicacion.Estado = "pausada"
	} else if publicacion.Estado == "pausada" {
		if !puedeTenerOtraActiva(&c.Controller, sesion.ID) {
			return
		}
		publicacion.Estado = "activa"
	} else {
		responderError(&c.Controller, 400, "Solo se pueden pausar o reactivar publicaciones activas o pausadas.")
		return
	}

	err = crud.Actualizar("publicaciones", id, publicacion, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responder(&c.Controller, 200, map[string]string{"estado": publicacion.Estado})
}

// GET/api/v1/favoritos
func (c *PublicacionesController) Favoritos() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	var favoritos []models.Favoritos
	err := services.NewCrudService().Listar("favoritos", &favoritos)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	ids := []string{}
	for _, f := range favoritos {
		if f.UsuarioId == sesion.ID {
			ids = append(ids, f.PublicacionId)
		}
	}
	responder(&c.Controller, 200, ids)
}

// POST/api/v1/favoritos/:id (si ya era favorito lo quita)
func (c *PublicacionesController) AlternarFavorito() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	publicacionId := c.Ctx.Input.Param(":id")
	crud := services.NewCrudService()

	var favoritos []models.Favoritos
	err := crud.Listar("favoritos", &favoritos)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, f := range favoritos {
		if f.UsuarioId == sesion.ID && f.PublicacionId == publicacionId {
			err = crud.Borrar("favoritos", f.Id)
			if err != nil {
				errorCrud(&c.Controller, err)
				return
			}
			responderVacio(&c.Controller)
			return
		}
	}

	// la publicacion tiene que existir para poder guardarla en favoritos
	var publicacion models.Publicacion
	err = crud.Obtener("publicaciones", publicacionId, &publicacion)
	if err != nil {
		if errors.Is(err, services.ErrNoEncontrado) {
			responderError(&c.Controller, 404, "Esa publicación no existe.")
			return
		}
		errorCrud(&c.Controller, err)
		return
	}

	nuevo := models.Favoritos{UsuarioId: sesion.ID, PublicacionId: publicacionId}

	err = crud.Crear("favoritos", nuevo, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}
	responderVacio(&c.Controller)
}

func validarPublicacion(d models.DatosPublicacion) string {
	if d.Tipo != "bien_fisico" && d.Tipo != "servicio" && d.Tipo != "bien_digital" {
		return "El tipo de publicacion no es valido."
	}
	if strings.TrimSpace(d.Titulo) == "" {
		return "El titulo es obligatorio."
	}
	if strings.TrimSpace(d.Descripcion) == "" {
		return "La descripcion es obligatoria."
	}
	// largos minimos y maximos (igual que en el formulario del cliente)
	largoTitulo := utf8.RuneCountInString(strings.TrimSpace(d.Titulo))
	if largoTitulo < 5 || largoTitulo > 60 {
		return "El nombre del intercambio debe tener entre 5 y 60 caracteres."
	}
	if utf8.RuneCountInString(strings.TrimSpace(d.Descripcion)) < 15 {
		return "La descripción debe tener al menos 15 caracteres."
	}
	if strings.TrimSpace(d.CategoriaId) == "" {
		return "Elige una categoria."
	}
	if d.Tipo != "bien_digital" && strings.TrimSpace(d.Municipio) == "" {
		return "El municipio es obligatorio."
	}
	if d.Tipo != "bien_digital" && buscarMunicipio(d.Municipio) == "" {
		return mensajeMunicipio
	}
	if d.Tipo == "bien_fisico" && strings.TrimSpace(d.Barrio) == "" {
		return "El barrio es obligatorio para un bien físico."
	}
	return ""
}

// El bien fisico lleva municipio y barrio, el servicio solo municipio
// Y el bien digital no lleva ubicacion
func armarPublicacion(p *models.Publicacion, d models.DatosPublicacion) {
	p.Tipo = d.Tipo
	p.CategoriaId = d.CategoriaId
	p.Titulo = strings.TrimSpace(d.Titulo)
	p.Descripcion = strings.TrimSpace(d.Descripcion)
	p.Ofreces = strings.TrimSpace(d.Ofreces)
	if p.Ofreces == "" {
		p.Ofreces = p.Titulo
	}
	p.Buscas = strings.TrimSpace(d.Buscas)
	p.Imagenes = d.Imagenes
	if p.Imagenes == nil {
		p.Imagenes = []string{}
	}

	p.Municipio = ""
	p.Barrio = ""
	p.CantidadDisponible = ""
	p.Disponibilidad = ""

	if d.Tipo == "bien_fisico" {
		p.Municipio = buscarMunicipio(d.Municipio)
		p.Barrio = d.Barrio
		p.CantidadDisponible = d.CantidadDisponible
		if p.CantidadDisponible == "" {
			p.CantidadDisponible = "1 unidad"
		}
		p.Disponibilidad = d.Disponibilidad
		if p.Disponibilidad == "" {
			p.Disponibilidad = "Por acordar"
		}
	}

	if d.Tipo == "servicio" {
		p.Municipio = buscarMunicipio(d.Municipio)
		p.CantidadDisponible = d.CantidadDisponible
		if p.CantidadDisponible == "" {
			p.CantidadDisponible = "1 sesion"
		}
		p.Disponibilidad = d.Disponibilidad
		if p.Disponibilidad == "" {
			p.Disponibilidad = "Por acordar"
		}
	}
}

// true si la publicacion tiene un trueque aceptado que no se ha cerrado
func tieneTruequeAceptado(publicacionId string) bool {
	var trueques []models.Trueque
	err := services.NewCrudService().Listar("trueques", &trueques)
	if err != nil {
		return false
	}

	for _, t := range trueques {
		if t.PublicacionId == publicacionId && t.Estado == "aceptado" {
			return true
		}
	}
	return false
}

// sin verificar la cuenta solo se pueden tener 3 publicaciones activas
// (asi se frena a quien crea muchas publicaciones falsas)
const maximoSinVerificar = 3

func puedeTenerOtraActiva(c *beego.Controller, usuarioId string) bool {
	crud := services.NewCrudService()

	var usuario models.Usuario
	err := crud.Obtener("usuarios", usuarioId, &usuario)
	if err != nil {
		errorCrud(c, err)
		return false
	}

	// verificado: sin limite
	if usuario.Verificacion == "verificado" {
		return true
	}

	var publicaciones []models.Publicacion
	err = crud.Listar("publicaciones", &publicaciones)
	if err != nil {
		errorCrud(c, err)
		return false
	}

	activas := 0
	for _, p := range publicaciones {
		if p.UsuarioId == usuarioId && p.Estado == "activa" {
			activas++
		}
	}

	if activas >= maximoSinVerificar {
		responderError(c, 403, "Sin verificar tu cuenta puedes tener máximo 3 publicaciones activas. Verifica tu cuenta desde tu perfil o pausa una de las que tienes.")
		return false
	}
	return true
}

// GET /api/v1/publicaciones/:id/contacto
// el telefono del dueño ya no viaja en la lista de usuarios.
// Se entrega solo a un usuario con sesion, de una publicacion activa que no sea suya
func (c *PublicacionesController) Contacto() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	if !usuarioPuedeActuar(&c.Controller, sesion.ID) {
		return
	}

	crud := services.NewCrudService()

	var publicacion models.Publicacion
	err := crud.Obtener("publicaciones", c.Ctx.Input.Param(":id"), &publicacion)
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

	responder(&c.Controller, 200, models.Contacto{Nombre: dueno.Nombre + " " + dueno.Apellido, Telefono: dueno.Telefono})
}
