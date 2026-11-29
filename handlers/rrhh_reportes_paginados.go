package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"atrevida-agenda-api/models"
	"atrevida-agenda-api/pagination"
	"atrevida-agenda-api/services"
	"atrevida-agenda-api/utils"

	"github.com/gin-gonic/gin"
)

// reportePersonalFiltrosCursor ata el cursor a los filtros: cambiar cualquiera invalida el cursor.
type reportePersonalFiltrosCursor struct {
	Periodo    string `json:"periodo,omitempty"`
	Fecha      string `json:"fecha,omitempty"`
	LocalID    int    `json:"local_id,omitempty"`
	Persona    string `json:"persona,omitempty"`
	Servicio   string `json:"servicio,omitempty"`
	Busqueda   string `json:"busqueda,omitempty"`
	OrdenarPor string `json:"ordenar_por,omitempty"`
	Sentido    string `json:"sentido,omitempty"`
}

type reportePersonalPedido struct {
	filtro  services.FiltroReportePersonal
	page    pagination.Request
	after   pagination.OffsetPosition
	filtros reportePersonalFiltrosCursor
}

// parseReportePersonal lee filtros, orden y pagina comunes. Estos reportes siempre paginan: sin limit usan 50.
func parseReportePersonal(c *gin.Context, ordenables pagination.Columns, scope string) (reportePersonalPedido, bool) {
	p := reportePersonalPedido{filtros: reportePersonalFiltrosCursor{
		Periodo: strings.ToLower(strings.TrimSpace(c.Query("periodo"))), Fecha: strings.TrimSpace(c.Query("fecha")),
		Persona: strings.TrimSpace(c.Query("persona")), Servicio: strings.TrimSpace(c.Query("servicio")),
		Busqueda: strings.TrimSpace(c.Query("busqueda")),
	}}
	page, ok := parsePagination(c)
	if !ok {
		return p, false
	}
	// Estos listados nunca se entregan enteros: sin limit ni cursor se usa la pagina por defecto.
	if !page.Enabled {
		page = pagination.Request{Enabled: true, Limit: pagination.DefaultLimit}
	}
	p.page = page
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return p, false
	}
	sort, ok := parseSort(c, ordenables)
	if !ok {
		return p, false
	}
	var localID *int
	if raw := strings.TrimSpace(c.Query("local_id")); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 {
			utils.RespondError(c, http.StatusBadRequest, "local_id invalido")
			return p, false
		}
		localID, p.filtros.LocalID = &id, id
	}
	if sort.Active() {
		p.filtros.OrdenarPor, p.filtros.Sentido = sort.Key, sort.Direction()
	}
	if p.after, ok = decodeOffsetCursor(c, page, scope, p.filtros); !ok {
		return p, false
	}
	p.filtro = services.FiltroReportePersonal{
		Periodo: p.filtros.Periodo, Fecha: p.filtros.Fecha, LocalID: localID, Persona: p.filtros.Persona,
		Servicio: p.filtros.Servicio, Busqueda: p.filtros.Busqueda, OrdenarPor: sort.Key, OrdenDesc: sort.Desc,
		Limit: page.QueryLimit(), Offset: p.after.Offset, Contar: includeTotal,
	}
	return p, true
}

// paginar recorta la pagina pedida, arma el cursor siguiente y agrega el total si se pidio.
func paginarReportePersonal[T any](c *gin.Context, p reportePersonalPedido, scope string, filas []T, total int) ([]T, *pagination.Metadata, bool) {
	filas, metadata, err := pagination.Build(filas, p.page, scope, p.filtros, func(T) any {
		return pagination.OffsetPosition{Offset: p.after.Offset + p.page.Limit}
	})
	if err != nil {
		utils.RespondError(c, http.StatusInternalServerError, err.Error())
		return nil, nil, false
	}
	if p.filtro.Contar {
		pagination.AddTotal(metadata, total)
	}
	return filas, metadata, true
}

type serviciosPersonalResponse struct {
	// Periodo y filas de esta pagina
	Reporte models.ServiciosPersonalRRHH `json:"reporte"`
	// Datos de paginacion; siempre viene
	Paginacion *pagination.Metadata `json:"paginacion"`
}

// GetServiciosPersonalRRHH godoc
// @Summary Servicios que realizo cada persona del personal
// @Description Tabla paginada con una fila por persona y servicio: cuantas veces cada persona realizo cada servicio en el periodo (semanal de lunes a domingo, quincenal del 1 al 15 y del 16 a fin de mes, o mensual) que contiene a la fecha, con su porcentaje sobre las atenciones de esa persona y la comparacion contra el periodo anterior. Solo cuenta atenciones activas; el servicio es el de la reserva (confirmado, si no el solicitado, si no el nombre) y las variantes de escritura (mayusculas, tildes, espacios) se cuentan juntas bajo servicio_clave. Las reservas sin servicio salen con servicio_clave "x" y servicio vacio. Nada se agrupa en "otros". Siempre pagina: sin limit usa 50 y el maximo es 100. Por defecto ordena por persona y, dentro de cada persona, del servicio que mas realizo al que menos; con ordenar_por el orden lo resuelve el servidor y los vacios van al final. El cursor solo vale con los mismos filtros y orden que lo generaron. Requiere token Bearer con rol admin_sys o coordinacion.
// @Tags RRHH
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param periodo query string false "semanal, quincenal o mensual" default(mensual)
// @Param fecha query string false "Cualquier dia del periodo, YYYY-MM-DD (por defecto hoy)"
// @Param local_id query int false "ID del local; sin el, todos los locales" example(1)
// @Param persona query string false "persona_clave de una persona (e<id> o n<nombre>); sin ella, todo el personal" example(e4)
// @Param servicio query string false "servicio_clave de un servicio (s:<servicio> o x); sin el, todos los servicios" example(s:masaje reductor)
// @Param busqueda query string false "Busqueda parcial por persona o servicio, sin importar tildes ni mayusculas" example(masaje)
// @Param ordenar_por query string false "Campo por el que ordenar; sin el, por persona y luego el mas realizado" Enums(nombre,servicio,cantidad,participacion_pct,cantidad_anterior,variacion_pct,clientes_distintos,minutos_atendidos,ultima_atencion) example(cantidad)
// @Param sentido query string false "Sentido del orden; solo con ordenar_por, por defecto asc" Enums(asc,desc) example(desc)
// @Param limit query int false "Tamano de pagina (1-100); por defecto 50" example(50)
// @Param cursor query string false "Cursor opaco devuelto en paginacion.next_cursor"
// @Param include_total query bool false "Incluye el total de registros y de paginas" example(true)
// @Success 200 {object} utils.APIResponse{data=serviciosPersonalResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: periodo, fecha, local_id, persona o servicio invalidos, ordenar_por fuera de la lista, sentido distinto de asc o desc, limit fuera de rango o cursor de otros filtros"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/rrhh/reportes/servicios-personal [get]
func (h *Container) GetServiciosPersonalRRHH(c *gin.Context) {
	const scope = "rrhh_servicios_personal"
	p, ok := parseReportePersonal(c, services.ServiciosPersonalOrdenables, scope)
	if !ok {
		return
	}
	reporte, total, err := h.RRHH.ServiciosPorPersonal(p.filtro)
	if err != nil {
		respondTrastiendaError(c, err)
		return
	}
	filas, metadata, ok := paginarReportePersonal(c, p, scope, reporte.Filas, total)
	if !ok {
		return
	}
	reporte.Filas = filas
	utils.Respond(c, http.StatusOK, serviciosPersonalResponse{Reporte: *reporte, Paginacion: metadata})
}

type atencionesPersonaResponse struct {
	// Periodo y atenciones de esta pagina
	Reporte models.AtencionesPersonaRRHH `json:"reporte"`
	// Datos de paginacion; siempre viene
	Paginacion *pagination.Metadata `json:"paginacion"`
}

// GetAtencionesPersonaRRHH godoc
// @Summary Atenciones que realizo una persona del personal
// @Description Lista paginada de las atenciones activas de una persona en el periodo (semanal, quincenal o mensual) que contiene a la fecha, con la reserva, el cliente, el servicio, el local y el horario de cada una. Sirve para revisar una por una las cifras de la tabla de servicios por personal: filtrando por servicio, el total coincide con su cantidad. persona es obligatoria y es la persona_clave del reporte. Siempre pagina: sin limit usa 50 y el maximo es 100. Por defecto de la mas reciente a la mas antigua. El cursor solo vale con los mismos filtros y orden que lo generaron. Requiere token Bearer con rol admin_sys o coordinacion.
// @Tags RRHH
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param persona query string true "persona_clave de la persona (e<id> o n<nombre>)" example(e4)
// @Param periodo query string false "semanal, quincenal o mensual" default(mensual)
// @Param fecha query string false "Cualquier dia del periodo, YYYY-MM-DD (por defecto hoy)"
// @Param local_id query int false "ID del local; sin el, todos los locales" example(1)
// @Param servicio query string false "servicio_clave de un servicio (s:<servicio> o x); sin el, todos" example(s:masaje reductor)
// @Param busqueda query string false "Busqueda parcial por cliente o servicio, sin importar tildes ni mayusculas" example(ana)
// @Param ordenar_por query string false "Campo por el que ordenar; sin el, la mas reciente primero" Enums(fecha,cliente_nombre,servicio,minutos,local_nombre) example(fecha)
// @Param sentido query string false "Sentido del orden; solo con ordenar_por, por defecto asc" Enums(asc,desc) example(desc)
// @Param limit query int false "Tamano de pagina (1-100); por defecto 50" example(50)
// @Param cursor query string false "Cursor opaco devuelto en paginacion.next_cursor"
// @Param include_total query bool false "Incluye el total de registros y de paginas" example(true)
// @Success 200 {object} utils.APIResponse{data=atencionesPersonaResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: persona faltante o invalida, periodo, fecha, local_id o servicio invalidos, ordenar_por fuera de la lista, sentido distinto de asc o desc, limit fuera de rango o cursor de otros filtros"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/rrhh/reportes/atenciones-persona [get]
func (h *Container) GetAtencionesPersonaRRHH(c *gin.Context) {
	const scope = "rrhh_atenciones_persona"
	p, ok := parseReportePersonal(c, services.AtencionesPersonaOrdenables, scope)
	if !ok {
		return
	}
	reporte, total, err := h.RRHH.AtencionesDePersona(p.filtro)
	if err != nil {
		respondTrastiendaError(c, err)
		return
	}
	atenciones, metadata, ok := paginarReportePersonal(c, p, scope, reporte.Atenciones, total)
	if !ok {
		return
	}
	reporte.Atenciones = atenciones
	utils.Respond(c, http.StatusOK, atencionesPersonaResponse{Reporte: *reporte, Paginacion: metadata})
}

type rankingServiciosResponse struct {
	// Periodo y filas de esta pagina
	Reporte models.RankingServiciosRRHH `json:"reporte"`
	// Datos de paginacion; siempre viene
	Paginacion *pagination.Metadata `json:"paginacion"`
}

// GetRankingServiciosRRHH godoc
// @Summary Servicios del periodo y quien los atiende mas y menos
// @Description Tabla paginada con una fila por servicio atendido en el periodo (semanal de lunes a domingo, quincenal del 1 al 15 y del 16 a fin de mes, o mensual) que contiene a la fecha: cuantas veces se atendio, su % sobre todas las atenciones, las horas de trabajo que suma segun el tiempo del servicio en el catalogo, cuantas personas lo atendieron, quien lo atendio mas y quien menos (null si lo atendio una sola persona; en empate, el primero por nombre) y la comparacion contra el periodo anterior. El tiempo del servicio se toma del catalogo de servicios por el nombre del servicio de la reserva (sin mayusculas, tildes ni espacios de mas); si hay varios con ese nombre se prefiere el que tiene tiempo, el del local de la atencion y el activo. Las atenciones cuyo servicio no esta en el catalogo o no tiene tiempo no suman minutos y se cuentan en sin_duracion_servicio. Solo cuenta atenciones activas. Nada se agrupa en "otros". Siempre pagina: sin limit usa 50 y el maximo es 100. Por defecto, del servicio mas atendido al menos atendido. El cursor solo vale con los mismos filtros y orden que lo generaron. Requiere token Bearer con rol admin_sys o coordinacion.
// @Tags RRHH
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param periodo query string false "semanal, quincenal o mensual" default(mensual)
// @Param fecha query string false "Cualquier dia del periodo, YYYY-MM-DD (por defecto hoy)"
// @Param local_id query int false "ID del local; sin el, todos los locales" example(1)
// @Param persona query string false "persona_clave de una persona (e<id> o n<nombre>); sin ella, todo el personal" example(e4)
// @Param servicio query string false "servicio_clave de un servicio (s:<servicio> o x); sin el, todos los servicios" example(s:tirzepatida)
// @Param busqueda query string false "Busqueda parcial por servicio, sin importar tildes ni mayusculas" example(tirze)
// @Param ordenar_por query string false "Campo por el que ordenar; sin el, el mas atendido primero" Enums(servicio,duracion_servicio_min,atenciones,participacion_pct,atenciones_anterior,variacion_pct,minutos_servicio,personas,clientes_distintos,top_nombre,ultima_atencion) example(minutos_servicio)
// @Param sentido query string false "Sentido del orden; solo con ordenar_por, por defecto asc" Enums(asc,desc) example(desc)
// @Param limit query int false "Tamano de pagina (1-100); por defecto 50" example(50)
// @Param cursor query string false "Cursor opaco devuelto en paginacion.next_cursor"
// @Param include_total query bool false "Incluye el total de registros y de paginas" example(true)
// @Success 200 {object} utils.APIResponse{data=rankingServiciosResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: periodo, fecha, local_id, persona o servicio invalidos, ordenar_por fuera de la lista, sentido distinto de asc o desc, limit fuera de rango o cursor de otros filtros"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/rrhh/reportes/servicios [get]
func (h *Container) GetRankingServiciosRRHH(c *gin.Context) {
	const scope = "rrhh_ranking_servicios"
	p, ok := parseReportePersonal(c, services.RankingServiciosOrdenables, scope)
	if !ok {
		return
	}
	reporte, total, err := h.RRHH.RankingServicios(p.filtro)
	if err != nil {
		respondTrastiendaError(c, err)
		return
	}
	filas, metadata, ok := paginarReportePersonal(c, p, scope, reporte.Filas, total)
	if !ok {
		return
	}
	reporte.Filas = filas
	utils.Respond(c, http.StatusOK, rankingServiciosResponse{Reporte: *reporte, Paginacion: metadata})
}
