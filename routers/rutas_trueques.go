package routers

import (
	beego "github.com/beego/beego/v2/server/web"

	"xchango_mid/controllers"
)

func init() {
	// trueques y notificaciones
	beego.Router("/api/v1/trueques", &controllers.TruequesController{}, "get:Listar;post:Solicitar")
	beego.Router("/api/v1/trueques/:id/aceptar", &controllers.TruequesController{}, "patch:Aceptar")
	beego.Router("/api/v1/trueques/:id/rechazar", &controllers.TruequesController{}, "patch:Rechazar")
	beego.Router("/api/v1/trueques/:id/confirmar", &controllers.TruequesController{}, "patch:Confirmar")
	// cancelar un trueque aceptado que no se va a dar
	beego.Router("/api/v1/trueques/:id/cancelar", &controllers.TruequesController{}, "patch:Cancelar")
	// el que propuso avisa que algo salio mal con el trueque
	beego.Router("/api/v1/trueques/:id/problema", &controllers.TruequesController{}, "patch:Problema")
	beego.Router("/api/v1/trueques/:id/calificar", &controllers.TruequesController{}, "patch:Calificar")
	// telefono de la otra persona del trueque
	beego.Router("/api/v1/trueques/:id/contacto", &controllers.TruequesController{}, "get:Contacto")
	beego.Router("/api/v1/notificaciones", &controllers.TruequesController{}, "get:Notificaciones")
	beego.Router("/api/v1/notificaciones/leidas", &controllers.TruequesController{}, "patch:MarcarTodasLeidas")
	beego.Router("/api/v1/notificaciones/:id/leida", &controllers.TruequesController{}, "patch:MarcarLeida")
}
