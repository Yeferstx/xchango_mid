package models

type Usuario struct {
	Id                  string  `json:"id,omitempty"`
	Nombre              string  `json:"nombre"`
	Apellido            string  `json:"apellido"`
	FechaNacimiento     string  `json:"fechaNacimiento,omitempty"`
	Email               string  `json:"email"`
	Telefono            string  `json:"telefono"`
	Estado              string  `json:"estado"`
	FechaRegistro       string  `json:"fechaRegistro"`
	Ubicacion           string  `json:"ubicacion"`
	Direccion           string  `json:"direccion"`
	Barrio              string  `json:"barrio"`
	NivelActividad      string  `json:"nivelActividad"`
	Avatar              string  `json:"avatar"`
	Descripcion         string  `json:"descripcion"`
	Verificacion        string  `json:"verificacion"`
	Calificacion        float64 `json:"calificacion"`
	TotalCalificaciones int     `json:"totalCalificaciones"`
	// cuantas personas distintas lo han calificado
	PersonasCalificaron int     `json:"personasCalificaron"`
	Publicaciones       int     `json:"publicaciones"`
	Intercambios        int     `json:"intercambios"`
	Reportes            int     `json:"reportes"`
}

// lo que se puede cambiar desde el perfil
type CambiosPerfil struct {
	Nombre    string `json:"nombre"`
	Apellido  string `json:"apellido"`
	Telefono  string `json:"telefono"`
	Ubicacion string `json:"ubicacion"`
	Direccion string `json:"direccion"`
	Barrio    string `json:"barrio"`
	// es puntero para saber si vino vacia (la quiere borrar) o no vino
	Descripcion *string `json:"descripcion"`
	Avatar      string  `json:"avatar"`
}

// lo que cualquiera puede ver de un usuario (GET /api/v1/usuarios)
// NO lleva correo, telefono, direccion, barrio ni fecha de nacimiento
type UsuarioPublico struct {
	Id                  string  `json:"id"`
	Nombre              string  `json:"nombre"`
	Apellido            string  `json:"apellido"`
	Avatar              string  `json:"avatar"`
	Ubicacion           string  `json:"ubicacion"`
	Descripcion         string  `json:"descripcion"`
	Estado              string  `json:"estado"`
	Verificacion        string  `json:"verificacion"`
	FechaRegistro       string  `json:"fechaRegistro"`
	NivelActividad      string  `json:"nivelActividad"`
	Calificacion        float64 `json:"calificacion"`
	TotalCalificaciones int     `json:"totalCalificaciones"`
	// cuantas personas distintas lo han calificado
	PersonasCalificaron int     `json:"personasCalificaron"`
	Publicaciones       int     `json:"publicaciones"`
	Intercambios        int     `json:"intercambios"`
}

// telefono de contacto, se entrega de a uno y solo cuando corresponde
type Contacto struct {
	Nombre   string `json:"nombre"`
	Telefono string `json:"telefono"`
}
