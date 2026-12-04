package controllers

import (
	"crypto/rand"
	"fmt"
	"html"
	"math/big"
	"net/mail"
	"os"
	"strings"
	"sync"
	"time"

	beego "github.com/beego/beego/v2/server/web"

	"xchango_mid/models"
	"xchango_mid/services"
)

// El pin se guarda en la ram, no en la base
var pines = make(map[string]models.CodigoPin)

// candado para que no se crucen las peticiones
var candadoPines sync.RWMutex

const maximoIntentos = 5

// tamaño maximo de la foto de perfil
const maximoAvatar = 300000

type AuthController struct {
	beego.Controller
}

// POST /api/v1/auth/pin
func (c *AuthController) EnviarPin() {
	var solicitud models.SolicitudPin

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	correo := strings.ToLower(strings.TrimSpace(solicitud.Correo))

	if correo == "" {
		responderError(&c.Controller, 400, "El correo es obligatorio.")
		return
	}

	_, err := mail.ParseAddress(correo)
	if err != nil {
		responderError(&c.Controller, 400, "El correo no tiene un formato válido.")
		return
	}

	// no se puede pedir otro PIN antes de 30 segundos
	candadoPines.RLock()
	anterior, hayAnterior := pines[correo]
	candadoPines.RUnlock()

	if hayAnterior && time.Since(anterior.Creado) < 30*time.Second {
		responderError(&c.Controller, 429, "Espera unos segundos para pedir otro PIN.")
		return
	}

	// miramos si el correo ya tiene cuenta
	var usuarios []models.Usuario
	err = services.NewCrudService().Listar("usuarios", &usuarios)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	requiereRegistro := true
	nombre := ""
	for _, u := range usuarios {
		if strings.ToLower(u.Email) == correo {
			requiereRegistro = false
			nombre = u.Nombre
			if u.Estado == "suspendido" {
				// se manda tambien el motivo para que lo vea en la pantalla de entrar
				responder(&c.Controller, 403, map[string]interface{}{
					"ok":      false,
					"mensaje": "Tu cuenta está suspendida.",
					"motivo":  motivoSuspension(u.Id),
				})
				return
			}
		}
	}

	// si va a entrar y no tiene cuenta no se manda el pin
	if solicitud.Modo == "entrar" && requiereRegistro {
		responderError(&c.Controller, 404, "No hay ninguna cuenta creada con ese correo. Regístrate primero.")
		return
	}

	// si se va a registrar y el correo ya tiene cuenta tampoco se manda
	if solicitud.Modo == "registro" && !requiereRegistro {
		responderError(&c.Controller, 409, "Ese correo ya tiene una cuenta. Inicia sesión en vez de registrarte.")
		return
	}

	pin, err := generarPin()
	if err != nil {
		responderError(&c.Controller, 500, "No se pudo generar el PIN.")
		return
	}

	candadoPines.Lock()
	pines[correo] = models.CodigoPin{
		Correo:   correo,
		Pin:      pin,
		Creado:   time.Now(),
		Vence:    time.Now().Add(10 * time.Minute),
		Intentos: 0,
		Activo:   true,
	}
	candadoPines.Unlock()

	err = mandarPin(correo, pin, nombre)
	if err != nil {
		candadoPines.Lock()
		delete(pines, correo)
		candadoPines.Unlock()

		responderError(&c.Controller, 500, "No se pudo enviar el correo: "+err.Error())
		return
	}

	responder(&c.Controller, 200, map[string]interface{}{
		"ok":               true,
		"mensaje":          "Te enviamos un PIN al correo.",
		"requiereRegistro": requiereRegistro,
	})
}

// POST /api/v1/auth/verificar
func (c *AuthController) VerificarPin() {
	var solicitud models.SolicitudVerificar

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	correo := strings.ToLower(strings.TrimSpace(solicitud.Correo))
	pin := strings.TrimSpace(solicitud.Pin)

	if correo == "" || pin == "" {
		responderError(&c.Controller, 400, "El correo y el PIN son obligatorios.")
		return
	}

	candadoPines.RLock()
	guardado, existe := pines[correo]
	candadoPines.RUnlock()

	if !existe {
		responderError(&c.Controller, 404, "No encontramos un PIN para ese correo. Pídelo de nuevo.")
		return
	}

	if !guardado.Activo {
		responderError(&c.Controller, 401, "Ese PIN ya no sirve. Pide uno nuevo.")
		return
	}

	if time.Now().After(guardado.Vence) {
		candadoPines.Lock()
		guardado.Activo = false
		pines[correo] = guardado
		candadoPines.Unlock()

		responderError(&c.Controller, 401, "El PIN se venció. Pide uno nuevo.")
		return
	}

	if pin != guardado.Pin {
		candadoPines.Lock()
		guardado.Intentos++
		if guardado.Intentos >= maximoIntentos {
			guardado.Activo = false
		}
		pines[correo] = guardado
		candadoPines.Unlock()

		if !guardado.Activo {
			responderError(&c.Controller, 401, "Demasiados intentos. Pide un PIN nuevo.")
			return
		}

		quedan := maximoIntentos - guardado.Intentos
		responderError(&c.Controller, 401, fmt.Sprintf("El PIN no coincide. Te quedan %d intentos.", quedan))
		return
	}

	// PIN bueno, ya no se puede volver a usar
	candadoPines.Lock()
	guardado.Activo = false
	pines[correo] = guardado
	candadoPines.Unlock()

	var usuarios []models.Usuario
	err := services.NewCrudService().Listar("usuarios", &usuarios)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// si tiene cuenta el token es de usuario, si no solo sirve para registrarse
	id := ""
	rol := "registro"
	for _, u := range usuarios {
		if strings.ToLower(u.Email) == correo {
			id = u.Id
			rol = "usuario"
		}
	}

	token, err := services.GenerarToken(id, correo, rol)
	if err != nil {
		responderError(&c.Controller, 500, "No se pudo crear el token.")
		return
	}

	responder(&c.Controller, 200, map[string]interface{}{
		"ok":               true,
		"token":            token,
		"requiereRegistro": rol == "registro",
	})
}

// POST /api/v1/auth/registro
func (c *AuthController) Registro() {
	claims, ok := leerToken(&c.Controller)
	if ok && claims.Rol == "usuario" {
		responderError(&c.Controller, 409, "Ese correo ya está registrado. Inicia sesión.")
		return
	}
	if !ok || claims.Rol != "registro" {
		responderError(&c.Controller, 401, "Primero verifica tu correo con el PIN.")
		return
	}

	var solicitud models.SolicitudRegistro

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	correo := strings.ToLower(strings.TrimSpace(solicitud.Email))
	nombre := strings.TrimSpace(solicitud.Nombre)
	apellido := strings.TrimSpace(solicitud.Apellido)

	if correo != claims.Correo {
		responderError(&c.Controller, 403, "El correo no es el que verificaste.")
		return
	}

	if nombre == "" {
		responderError(&c.Controller, 400, "El nombre es obligatorio.")
		return
	}

	if apellido == "" {
		responderError(&c.Controller, 400, "El apellido es obligatorio.")
		return
	}

	mensaje := validarEdad(solicitud.FechaNacimiento)
	if mensaje != "" {
		responderError(&c.Controller, 400, mensaje)
		return
	}

	direccion := strings.TrimSpace(solicitud.Direccion)
	barrio := strings.TrimSpace(solicitud.Barrio)

	if direccion == "" {
		responderError(&c.Controller, 400, "La dirección es obligatoria.")
		return
	}

	if barrio == "" {
		responderError(&c.Controller, 400, "El barrio es obligatorio.")
		return
	}

	celular, celularBueno := limpiarCelular(solicitud.Telefono)
	if !celularBueno {
		responderError(&c.Controller, 400, mensajeCelular)
		return
	}

	crud := services.NewCrudService()

	var usuarios []models.Usuario
	err := crud.Listar("usuarios", &usuarios)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, u := range usuarios {
		if strings.ToLower(u.Email) == correo {
			responderError(&c.Controller, 409, "Ese correo ya está registrado.")
			return
		}
	}

	ubicacion := strings.TrimSpace(solicitud.Ubicacion)
	if ubicacion == "" {
		ubicacion = "Yopal"
	}
	ubicacion = buscarMunicipio(ubicacion)
	if ubicacion == "" {
		responderError(&c.Controller, 400, mensajeMunicipio)
		return
	}

	// si no manda foto queda vacia y sale la de por defecto
	avatar := ""
	if solicitud.Avatar != "" {
		if !strings.HasPrefix(solicitud.Avatar, "data:image/") {
			responderError(&c.Controller, 400, "La foto de perfil no es válida.")
			return
		}
		if len(solicitud.Avatar) > maximoAvatar {
			responderError(&c.Controller, 400, "La foto de perfil es muy pesada.")
			return
		}
		avatar = solicitud.Avatar
	}

	nuevo := models.Usuario{
		Nombre:          nombre,
		Apellido:        apellido,
		FechaNacimiento: strings.TrimSpace(solicitud.FechaNacimiento),
		Direccion:       direccion,
		Barrio:          barrio,
		Email:           correo,
		Telefono:        celular,
		Estado:          "activo",
		FechaRegistro:   hoy(),
		Ubicacion:       ubicacion,
		NivelActividad:  "bajo",
		Avatar:          avatar,
		Verificacion:    "no_verificado",
	}

	var creado models.Usuario
	err = crud.Crear("usuarios", nuevo, &creado)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	token, err := services.GenerarToken(creado.Id, creado.Email, "usuario")
	if err != nil {
		responderError(&c.Controller, 500, "No se pudo crear el token.")
		return
	}

	responder(&c.Controller, 201, map[string]interface{}{
		"token":   token,
		"usuario": creado,
	})
}

// revisa que la fecha este bien y que sea mayor de edad
// si esta bien devuelve vacio
func validarEdad(fecha string) string {
	fecha = strings.TrimSpace(fecha)

	if fecha == "" {
		return "La fecha de nacimiento es obligatoria."
	}

	nacimiento, err := time.Parse("2006-01-02", fecha)
	if err != nil {
		return "La fecha de nacimiento debe tener el formato aaaa-mm-dd."
	}

	ahoraMismo := time.Now()

	if nacimiento.After(ahoraMismo) {
		return "La fecha de nacimiento no puede ser futura."
	}

	edad := ahoraMismo.Year() - nacimiento.Year()

	// si no ha cumplido este año se le quita uno
	if ahoraMismo.Month() < nacimiento.Month() ||
		(ahoraMismo.Month() == nacimiento.Month() && ahoraMismo.Day() < nacimiento.Day()) {
		edad--
	}

	if edad < 18 {
		return "Debes ser mayor de 18 años para registrarte."
	}

	return ""
}

const mensajeCelular = "El celular debe tener 10 dígitos y empezar por 3. Ejemplo: 3001234567."

// deja el celular con 10 numeros, si no sirve devuelve false
func limpiarCelular(texto string) (string, bool) {
	numeros := soloNumeros(texto)

	if len(numeros) == 12 && strings.HasPrefix(numeros, "57") {
		numeros = numeros[2:]
	}

	if len(numeros) != 10 || !strings.HasPrefix(numeros, "3") {
		return "", false
	}

	return numeros, true
}

// deja solo los digitos de un telefono
func soloNumeros(texto string) string {
	resultado := ""
	for _, letra := range texto {
		if letra >= '0' && letra <= '9' {
			resultado += string(letra)
		}
	}
	return resultado
}

// GET /api/v1/auth/perfil
func (c *AuthController) Perfil() {
	claims, ok := exigirUsuario(&c.Controller)
	if !ok {
		return
	}

	usuarios, err := cargarUsuarios()
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, u := range usuarios {
		if u.Id == claims.ID {
			if u.Estado == "suspendido" {
				responderError(&c.Controller, 403, "Tu cuenta está suspendida.")
				return
			}
			responder(&c.Controller, 200, u)
			return
		}
	}

	responderError(&c.Controller, 404, "No encontramos tu cuenta.")
}

// PUT /api/v1/usuarios/perfil
func (c *AuthController) ActualizarPerfil() {
	claims, ok := exigirUsuario(&c.Controller)
	if !ok {
		return
	}

	var cambios models.CambiosPerfil

	if !leerCuerpo(&c.Controller, &cambios) {
		return
	}

	crud := services.NewCrudService()

	var usuario models.Usuario
	err := crud.Obtener("usuarios", claims.ID, &usuario)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	if usuario.Estado == "suspendido" {
		responderError(&c.Controller, 403, "Tu cuenta está suspendida.")
		return
	}

	// solo se cambia lo que venga con algo escrito
	if strings.TrimSpace(cambios.Nombre) != "" {
		usuario.Nombre = strings.TrimSpace(cambios.Nombre)
	}
	if strings.TrimSpace(cambios.Apellido) != "" {
		usuario.Apellido = strings.TrimSpace(cambios.Apellido)
	}
	if strings.TrimSpace(cambios.Telefono) != "" {
		celular, celularBueno := limpiarCelular(cambios.Telefono)
		if !celularBueno {
			responderError(&c.Controller, 400, mensajeCelular)
			return
		}
		usuario.Telefono = celular
	}
	if strings.TrimSpace(cambios.Ubicacion) != "" {
		municipio := buscarMunicipio(cambios.Ubicacion)
		if municipio == "" {
			responderError(&c.Controller, 400, mensajeMunicipio)
			return
		}
		usuario.Ubicacion = municipio
	}
	if strings.TrimSpace(cambios.Direccion) != "" {
		usuario.Direccion = strings.TrimSpace(cambios.Direccion)
	}
	if strings.TrimSpace(cambios.Barrio) != "" {
		usuario.Barrio = strings.TrimSpace(cambios.Barrio)
	}
	// la descripcion si se puede dejar vacia (si la borra se guarda vacia)
	if cambios.Descripcion != nil {
		descripcion := strings.TrimSpace(*cambios.Descripcion)
		if contarLetras(descripcion) > 300 {
			responderError(&c.Controller, 400, "La descripción no puede pasar de 300 caracteres.")
			return
		}
		usuario.Descripcion = descripcion
	}
	if cambios.Avatar != "" {
		if !strings.HasPrefix(cambios.Avatar, "data:image/") {
			responderError(&c.Controller, 400, "La foto de perfil no es válida.")
			return
		}
		if len(cambios.Avatar) > maximoAvatar {
			responderError(&c.Controller, 400, "La foto de perfil es muy pesada.")
			return
		}
		usuario.Avatar = cambios.Avatar
	}

	err = crud.Actualizar("usuarios", usuario.Id, usuario, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	usuarios, err := cargarUsuarios()
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, u := range usuarios {
		if u.Id == usuario.Id {
			responder(&c.Controller, 200, u)
			return
		}
	}

	responder(&c.Controller, 200, usuario)
}

// GET /api/v1/usuarios
func (c *AuthController) ListarUsuarios() {
	var usuarios []models.Usuario
	err := services.NewCrudService().Listar("usuarios", &usuarios)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// esta ruta la puede ver cualquiera (aun sin sesion),
	// por eso se copia solo la parte publica de cada usuario.
	// Los datos propios se piden en /auth/perfil y el telefono en /contacto
	publicos := []models.UsuarioPublico{}
	for _, u := range usuarios {
		publicos = append(publicos, models.UsuarioPublico{
			Id:                  u.Id,
			Nombre:              u.Nombre,
			Apellido:            u.Apellido,
			Avatar:              u.Avatar,
			Ubicacion:           u.Ubicacion,
			Descripcion:         u.Descripcion,
			Estado:              u.Estado,
			Verificacion:        u.Verificacion,
			FechaRegistro:       u.FechaRegistro,
			NivelActividad:      u.NivelActividad,
			Calificacion:        u.Calificacion,
			TotalCalificaciones: u.TotalCalificaciones,
			PersonasCalificaron: u.PersonasCalificaron,
			Publicaciones:       u.Publicaciones,
			Intercambios:        u.Intercambios,
		})
	}

	responder(&c.Controller, 200, publicos)
}

// cuentas de prueba del panel, las mismas de data/admins.json del cliente

// POST /api/v1/auth/admin/login
func (c *AuthController) LoginAdmin() {
	var datos models.LoginAdmin

	if !leerCuerpo(&c.Controller, &datos) {
		return
	}

	email := strings.ToLower(strings.TrimSpace(datos.Email))
	if email == "" || datos.Password == "" {
		responderError(&c.Controller, 400, "Escribe tu correo y tu contraseña.")
		return
	}

	crud := services.NewCrudService()

	// la contraseña se compara dentro de PostgreSQL
	// (el MID nunca recibe el hash) y SOLO se aceptan admins que existan en la base.
	// Antes, si el correo era de una cuenta de prueba y no existia, se volvia a crear.
	var admin models.AdminUsuario
	err := crud.Crear("acceso-admin", map[string]string{"email": email, "clave": datos.Password}, &admin)
	if err == services.ErrNoEncontrado {
		responderError(&c.Controller, 401, "Correo o contraseña incorrectos.")
		return
	}
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// solo entra si la cuenta esta activa
	if admin.Estado != "activo" {
		responderError(&c.Controller, 403, "Esta cuenta está inactiva.")
		return
	}

	admin.UltimoAcceso = ahora()
	err = crud.Actualizar("admins", admin.Id, admin, nil)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	token, err := services.GenerarToken(admin.Id, admin.Email, admin.Rol)
	if err != nil {
		responderError(&c.Controller, 500, "No se pudo crear el token.")
		return
	}

	responder(&c.Controller, 200, map[string]interface{}{
		"token": token,
		"admin": admin,
	})
}

func generarPin() (string, error) {
	numero, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%04d", numero.Int64()), nil
}

func mandarPin(correo string, pin string, nombre string) error {
	if !beego.AppConfig.DefaultBool("enviar_correo", false) {
		fmt.Println("PIN para", correo, "->", pin)
		return nil
	}

	servicioGmail, err := services.NuevoServicioGmail()
	if err != nil {
		return err
	}

	plantilla, err := os.ReadFile("templates/correo_pin.html")
	if err != nil {
		return err
	}

	logo, _ := os.ReadFile("templates/logo.png")

	// si el usuario ya tiene cuenta se saluda por su nombre
	saludo := "Hola"
	if strings.TrimSpace(nombre) != "" {
		saludo = "Hola, " + html.EscapeString(strings.Fields(nombre)[0])
	}

	cuerpo := strings.ReplaceAll(string(plantilla), "{{PIN}}", pin)
	cuerpo = strings.ReplaceAll(cuerpo, "{{SALUDO}}", saludo)

	_, err = servicioGmail.EnviarCorreo(correo, "Tu PIN de XchanGo", cuerpo, logo)
	return err
}

// DELETE /api/v1/usuarios/perfil
// El usuario elimina su propia cuenta. La cuenta no se borra, se marca como eliminada
func (c *AuthController) EliminarCuenta() {
	sesion, valido := exigirUsuario(&c.Controller)
	if !valido {
		return
	}

	crud := services.NewCrudService()

	var trueques []models.Trueque
	err := crud.Listar("trueques", &trueques)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// no se puede eliminar la cuenta con trueques abiertos
	for _, t := range trueques {
		abierto := t.Estado == "pendiente" || t.Estado == "aceptado"
		if abierto && (t.SolicitanteId == sesion.ID || t.PropietarioId == sesion.ID) {
			responderError(&c.Controller, 400, "Tienes trueques abiertos. Ciérralos antes de eliminar tu cuenta.")
			return
		}
	}

	var publicaciones []models.Publicacion
	err = crud.Listar("publicaciones", &publicaciones)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// las publicaciones de la cuenta dejan de mostrarse
	for _, p := range publicaciones {
		if p.UsuarioId == sesion.ID && p.Estado != "eliminada" {
			p.Estado = "eliminada"
			err = crud.Actualizar("publicaciones", p.Id, p, nil)
			if err != nil {
				errorCrud(&c.Controller, err)
				return
			}
		}
	}

	err = crud.Borrar("usuarios", sesion.ID)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	responderVacio(&c.Controller)
}

// POST /api/v1/auth/apelacion
// el usuario suspendido escribe por que le deben quitar la suspension
// y le llega a los moderadores como alerta en el panel
func (c *AuthController) Apelacion() {
	var solicitud models.SolicitudApelacion

	if !leerCuerpo(&c.Controller, &solicitud) {
		return
	}

	correo := strings.ToLower(strings.TrimSpace(solicitud.Correo))
	explicacion := strings.TrimSpace(solicitud.Explicacion)

	if correo == "" {
		responderError(&c.Controller, 400, "Escribe tu correo.")
		return
	}

	if contarLetras(explicacion) < 10 {
		responderError(&c.Controller, 400, "Cuéntale al moderador un poco más de lo que pasó.")
		return
	}

	if contarLetras(explicacion) > 150 {
		responderError(&c.Controller, 400, "La explicación puede tener máximo 150 caracteres.")
		return
	}

	crud := services.NewCrudService()

	var usuarios []models.Usuario
	err := crud.Listar("usuarios", &usuarios)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	// solo puede escribir alguien que de verdad este suspendido
	var usuario *models.Usuario
	for i := range usuarios {
		if strings.ToLower(usuarios[i].Email) == correo {
			usuario = &usuarios[i]
		}
	}

	if usuario == nil || usuario.Estado != "suspendido" {
		responderError(&c.Controller, 400, "Esa cuenta no está suspendida.")
		return
	}

	// si ya mando una y nadie la ha leido, no se manda otra
	var alertas []models.Alerta
	err = crud.Listar("alertas", &alertas)
	if err != nil {
		errorCrud(&c.Controller, err)
		return
	}

	for _, a := range alertas {
		if a.Titulo == tituloApelacion && !a.Leida && strings.Contains(a.Mensaje, "("+correo+")") {
			responderError(&c.Controller, 409, "Ya enviaste tu explicación. Un moderador la va a revisar.")
			return
		}
	}

	mensaje := usuario.Nombre + " " + usuario.Apellido + " (" + correo + ") dice: " + explicacion
	letras := []rune(mensaje)
	if len(letras) > 255 {
		mensaje = string(letras[:255])
	}

	crearAlerta("usuario", tituloApelacion, mensaje, "alta")

	responderVacio(&c.Controller)
}

const tituloApelacion = "Pide que le quiten la suspensión"

// el motivo de la ultima suspension de un usuario (sale del historial del panel)
func motivoSuspension(usuarioId string) string {
	var acciones []models.AccionAdmin
	err := services.NewCrudService().Listar("historial-acciones", &acciones)
	if err != nil {
		return ""
	}

	motivo := ""
	var masReciente time.Time
	for _, a := range acciones {
		if a.UsuarioId == usuarioId && a.Accion == "Suspensión" {
			fecha := leerFecha(a.Fecha)
			if motivo == "" || fecha.After(masReciente) {
				motivo = a.Descripcion
				masReciente = fecha
			}
		}
	}
	return motivo
}

// cuando el admin suspende o reactiva, las explicaciones viejas de ese usuario
// quedan como leidas (asi puede mandar otra si lo vuelven a suspender)
func cerrarApelaciones(correo string) {
	crud := services.NewCrudService()

	var alertas []models.Alerta
	err := crud.Listar("alertas", &alertas)
	if err != nil {
		return
	}

	for _, a := range alertas {
		if a.Titulo == tituloApelacion && !a.Leida && strings.Contains(a.Mensaje, "("+strings.ToLower(correo)+")") {
			a.Leida = true
			crud.Actualizar("alertas", a.Id, a, nil)
		}
	}
}
