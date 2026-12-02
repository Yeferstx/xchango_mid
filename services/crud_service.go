package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	beego "github.com/beego/beego/v2/server/web"
)

var ErrNoEncontrado = errors.New("no encontrado")

// el CRUD rechazo un dato (codigo 400) o dijo que ya existe (codigo 409)
var ErrDatoInvalido = errors.New("dato invalido")
var ErrYaExiste = errors.New("ya existe")

// habla con el CRUD, que es el que guarda en la base de datos
type CrudService struct {
	URL     string
	Cliente *http.Client
}

func NewCrudService() *CrudService {
	return &CrudService{
		URL: beego.AppConfig.DefaultString("url_crud", "http://localhost:3000"),
		// en Render el CRUD se duerme y tarda hasta un minuto en despertar
		Cliente: &http.Client{Timeout: 60 * time.Second},
	}
}

// trae toda una coleccion
func (s *CrudService) Listar(coleccion string, destino interface{}) error {
	return s.pedir("GET", coleccion, nil, destino)
}

func (s *CrudService) Obtener(coleccion string, id string, destino interface{}) error {
	return s.pedir("GET", coleccion+"/"+id, nil, destino)
}

func (s *CrudService) Crear(coleccion string, dato interface{}, destino interface{}) error {
	return s.pedir("POST", coleccion, dato, destino)
}

func (s *CrudService) Actualizar(coleccion string, id string, dato interface{}, destino interface{}) error {
	return s.pedir("PUT", coleccion+"/"+id, dato, destino)
}

func (s *CrudService) Borrar(coleccion string, id string) error {
	return s.pedir("DELETE", coleccion+"/"+id, nil, nil)
}

func (s *CrudService) pedir(metodo string, ruta string, dato interface{}, destino interface{}) error {
	var cuerpo bytes.Buffer

	if dato != nil {
		err := json.NewEncoder(&cuerpo).Encode(dato)
		if err != nil {
			return fmt.Errorf("error armando el JSON: %w", err)
		}
	}

	// en Render el CRUD se duerme y mientras despierta responde 502 o 503
	// por eso se vuelve a intentar cada 5 segundos, maximo 12 veces (un minuto)
	var respuesta *http.Response
	for intento := 1; intento <= 12; intento++ {
		peticion, err := http.NewRequest(metodo, s.URL+"/"+ruta, bytes.NewReader(cuerpo.Bytes()))
		if err != nil {
			return fmt.Errorf("error creando la peticion: %w", err)
		}
		peticion.Header.Set("Content-Type", "application/json")
		// sin esta clave el CRUD responde 401
		peticion.Header.Set("X-Clave-Servicio", beego.AppConfig.DefaultString("clave_servicio", ""))

		respuesta, err = s.Cliente.Do(peticion)

		despertando := false
		if err != nil {
			despertando = true
		} else if respuesta.StatusCode == 502 || respuesta.StatusCode == 503 || respuesta.StatusCode == 504 {
			despertando = true
			respuesta.Body.Close()
		}

		if !despertando {
			break
		}

		if intento == 12 {
			if err != nil {
				return fmt.Errorf("no se pudo conectar con el CRUD: %w", err)
			}
			return fmt.Errorf("el CRUD respondio con codigo %d", respuesta.StatusCode)
		}

		time.Sleep(5 * time.Second)
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode == http.StatusNotFound {
		return ErrNoEncontrado
	}

	if respuesta.StatusCode == http.StatusBadRequest {
		return ErrDatoInvalido
	}

	if respuesta.StatusCode == http.StatusConflict {
		return ErrYaExiste
	}

	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return fmt.Errorf("el CRUD respondio con codigo %d", respuesta.StatusCode)
	}

	if destino == nil || respuesta.StatusCode == http.StatusNoContent {
		return nil
	}

	err := json.NewDecoder(respuesta.Body).Decode(destino)
	if err != nil {
		return fmt.Errorf("error leyendo la respuesta del CRUD: %w", err)
	}

	return nil
}
