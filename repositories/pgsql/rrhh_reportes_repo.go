package pgsql

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"atrevida-agenda-api/pagination"
)

// Expresiones compartidas por los reportes de personal. Las claves de persona y de servicio se calculan
// aqui (no en Go) para que el ranking, la tabla de servicios por personal y el detalle de una persona
// agrupen exactamente igual.
const (
	// servicioTextoSQL es el servicio de la reserva (confirmado, si no el solicitado, si no el nombre)
	// sin espacios de mas.
	servicioTextoSQL = `REGEXP_REPLACE(COALESCE(NULLIF(BTRIM(r.servicio_confirmado), ''), NULLIF(BTRIM(r.servicio_solicitado), ''), NULLIF(BTRIM(r.servicio_nombre), ''), ''), '\s+', ' ', 'g')`
	// personaClaveSQL identifica a quien atendio: "e<id>" si es empleado de RRHH; si no, "n" + el nombre
	// escrito en minusculas y sin espacios de mas.
	personaClaveSQL = `CASE WHEN a.empleado_id IS NOT NULL THEN 'e' || a.empleado_id::text
	                        ELSE 'n' || LOWER(REGEXP_REPLACE(BTRIM(a.empleado_nombre), '\s+', ' ', 'g')) END`
)

// servicioClaveSQL agrupa las variantes de escritura de un servicio: sin mayusculas, tildes ni espacios de mas.
// "x" es una atencion cuya reserva no tiene servicio.
var servicioClaveSQL = fmt.Sprintf(`CASE WHEN %[1]s = '' THEN 'x' ELSE 's:' || TRANSLATE(LOWER(%[1]s), %[2]s, 'aeiouun') END`, servicioTextoSQL, acentosSQL)

// atencionesPersonalBaseSQL aplana cada atencion activa con sus claves. Lo usan los tres reportes.
var atencionesPersonalBaseSQL = fmt.Sprintf(`
		SELECT a.id AS atencion_id, a.reserva_id, a.fecha_atencion, a.hora_inicio, a.hora_fin, a.local_id,
		       COALESCE(l.nombre, NULLIF(BTRIM(a.lugar), ''), 'Sin local') AS local_nombre,
		       a.empleado_id,
		       COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', e.nombre, e.apellido)), ''), BTRIM(a.empleado_nombre)) AS nombre,
		       e.cargo,
		       %s AS persona_clave,
		       %s AS servicio,
		       %s AS servicio_clave,
		       CASE WHEN a.hora_inicio IS NOT NULL AND a.hora_fin IS NOT NULL
		            THEN (EXTRACT(EPOCH FROM (a.hora_fin - a.hora_inicio)) / 60)::float8 END AS minutos,
		       COALESCE('c' || r.cliente_id::text, 't' || NULLIF(BTRIM(r.numero_telefono), ''), 'r' || r.id::text) AS cliente,
		       r.cliente_id,
		       COALESCE(NULLIF(BTRIM(r.cliente), ''), NULLIF(BTRIM(r.numero_telefono), ''), 'Sin nombre') AS cliente_nombre,
		       COALESCE(NULLIF(BTRIM(a.registrado_por), ''), 'Sin usuario') AS registrado_por
		FROM atenciones a
		JOIN reservas r ON r.id = a.reserva_id
		LEFT JOIN empleados e ON e.id = a.empleado_id
		LEFT JOIN locales l ON l.id = a.local_id
		WHERE a.activo = TRUE`, personaClaveSQL, servicioTextoSQL, servicioClaveSQL)

// AtencionReporteFila es una atencion activa aplanada para el reporte de personal de RRHH.
type AtencionReporteFila struct {
	Fecha       time.Time `db:"fecha_atencion"`
	LocalID     *int      `db:"local_id"`
	LocalNombre string    `db:"local_nombre"`
	EmpleadoID  *int      `db:"empleado_id"`
	// Nombre actual del empleado si esta vinculado; si no, el nombre escrito al registrar.
	Nombre string  `db:"nombre"`
	Cargo  *string `db:"cargo"`
	// Clave de quien atendio ("e<id>" o "n<nombre>"); la misma que usan los reportes paginados.
	PersonaClave string `db:"persona_clave"`
	// Minutos entre hora_inicio y hora_fin; nil si falta alguna.
	Minutos *float64 `db:"minutos"`
	// Identidad del cliente: su id, o su telefono, o la reserva si no hay otro dato.
	Cliente  string `db:"cliente"`
	Servicio string `db:"servicio"`
	// Clave del servicio sin mayusculas, tildes ni espacios de mas; "x" si la reserva no tiene servicio.
	ServicioClave string `db:"servicio_clave"`
	RegistradoPor string `db:"registrado_por"`
}

// AtencionesParaReporte devuelve las atenciones activas con fecha entre desde y hasta (incluidos).
func (r *RRHHRepo) AtencionesParaReporte(desde, hasta time.Time) ([]AtencionReporteFila, error) {
	out := []AtencionReporteFila{}
	err := r.db.Select(&out, `
		SELECT fecha_atencion, local_id, local_nombre, empleado_id, nombre, cargo, persona_clave,
		       minutos, cliente, servicio, servicio_clave, registrado_por
		FROM (`+atencionesPersonalBaseSQL+` AND a.fecha_atencion BETWEEN $1 AND $2) b
		ORDER BY fecha_atencion, atencion_id`, desde, hasta)
	if err != nil {
		return nil, fmt.Errorf("error al leer atenciones para el reporte: %w", err)
	}
	return out, nil
}

// filtroPersonaSQL agrega la condicion de una persona usando el indice de empleado cuando la clave es "e<id>".
// Devuelve false si la clave no tiene forma valida.
func filtroPersonaSQL(clave string, add func(cond string, v any)) bool {
	switch {
	case strings.HasPrefix(clave, "e"):
		id, err := strconv.Atoi(clave[1:])
		if err != nil || id <= 0 {
			return false
		}
		add("a.empleado_id = $%d", id)
	case strings.HasPrefix(clave, "n"):
		add("a.empleado_id IS NULL AND "+personaClaveSQL+" = $%d", clave)
	default:
		return false
	}
	return true
}

// ValidarPersonaClave dice si la clave tiene la forma "e<id>" o "n<nombre>".
func ValidarPersonaClave(clave string) bool {
	return filtroPersonaSQL(clave, func(string, any) {})
}

// ValidarServicioClave dice si la clave tiene la forma "s:<servicio>" o es "x" (sin servicio).
func ValidarServicioClave(clave string) bool {
	return clave == "x" || (strings.HasPrefix(clave, "s:") && len(clave) > 2)
}

type sqlArgs struct {
	conds []string
	args  []any
}

func (s *sqlArgs) add(cond string, v any) {
	s.args = append(s.args, v)
	s.conds = append(s.conds, fmt.Sprintf(cond, len(s.args)))
}

// columnasSQL marca donde van las columnas del SELECT final: la misma consulta sirve para leer la pagina y para contar.
const columnasSQL = "{{columnas}}"

func conColumnas(consulta, columnas string) string {
	return strings.Replace(consulta, columnasSQL, columnas, 1)
}

func (s *sqlArgs) where() string {
	if len(s.conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(s.conds, " AND ")
}

// ─── Servicios por personal ──────────────────────────────────────────────────

// FiltroServiciosPersonal filtra la tabla de servicios por personal de un periodo.
type FiltroServiciosPersonal struct {
	Desde, Hasta, AntDesde, AntHasta time.Time
	// LocalID nil = todos los locales.
	LocalID *int
	// PersonaClave "" = todas las personas.
	PersonaClave string
	// ServicioClave "" = todos los servicios.
	ServicioClave string
	// Busqueda parcial por persona o servicio, sin tildes ni mayusculas.
	Busqueda   string
	OrdenarPor string
	OrdenDesc  bool
	// Limit es cuantas filas leer desde Offset; 0 = todas.
	Limit  int
	Offset int
}

// ServicioPersonalFila es un servicio que realizo una persona en el periodo.
type ServicioPersonalFila struct {
	PersonaClave        string    `db:"persona_clave"`
	EmpleadoID          *int      `db:"empleado_id"`
	Nombre              string    `db:"nombre"`
	Cargo               *string   `db:"cargo"`
	Locales             string    `db:"locales"`
	ServicioClave       string    `db:"servicio_clave"`
	Servicio            string    `db:"servicio"`
	Cantidad            int       `db:"cantidad"`
	TotalPersona        int       `db:"total_persona"`
	ParticipacionPct    float64   `db:"participacion_pct"`
	CantidadAnterior    int       `db:"cantidad_anterior"`
	VariacionPct        *float64  `db:"variacion_pct"`
	ClientesDistintos   int       `db:"clientes_distintos"`
	MinutosAtendidos    float64   `db:"minutos_atendidos"`
	DuracionPromedioMin *float64  `db:"duracion_promedio_min"`
	UltimaAtencion      time.Time `db:"ultima_atencion"`
}

// ServiciosPersonalOrdenables son las columnas por las que se puede ordenar (ordenar_por).
var ServiciosPersonalOrdenables = pagination.Columns{
	"nombre":             textoOrden("f.nombre"),
	"servicio":           textoOrden("f.servicio"),
	"cantidad":           "f.cantidad",
	"participacion_pct":  "f.participacion_pct",
	"cantidad_anterior":  "f.cantidad_anterior",
	"variacion_pct":      "f.variacion_pct",
	"clientes_distintos": "f.clientes_distintos",
	"minutos_atendidos":  "f.minutos_atendidos",
	"ultima_atencion":    "f.ultima_atencion",
}

// serviciosPersonalSQL arma el CTE "filas" (una por persona y servicio) y el filtro posterior. Los porcentajes
// se calculan antes de buscar o filtrar por servicio: siempre son sobre todas las atenciones de la persona.
func serviciosPersonalSQL(f FiltroServiciosPersonal) (string, []any) {
	base := &sqlArgs{}
	base.add("a.fecha_atencion >= $%d", f.AntDesde)
	base.add("a.fecha_atencion <= $%d", f.Hasta)
	if f.LocalID != nil {
		base.add("a.local_id = $%d", *f.LocalID)
	}
	if f.PersonaClave != "" {
		filtroPersonaSQL(f.PersonaClave, base.add)
	}
	// El inicio del periodo actual separa las filas de "actual" y "anterior".
	base.args = append(base.args, f.Desde)
	desde := len(base.args)

	post := &sqlArgs{args: base.args}
	if f.ServicioClave != "" {
		post.add("f.servicio_clave = $%d", f.ServicioClave)
	}
	if q := textoAtencionNormalizado(f.Busqueda); q != "" {
		post.args = append(post.args, "%"+q+"%")
		n := len(post.args)
		post.conds = append(post.conds, fmt.Sprintf("(%s LIKE $%d OR %s LIKE $%d)",
			textoBusquedaAtencion("f.nombre"), n, textoBusquedaAtencion("f.servicio"), n))
	}

	cte := fmt.Sprintf(`
		WITH base AS (%[1]s%[2]s),
		actual AS (
			SELECT persona_clave, servicio_clave,
			       MAX(empleado_id) AS empleado_id,
			       MODE() WITHIN GROUP (ORDER BY nombre) AS nombre,
			       MAX(cargo) AS cargo,
			       STRING_AGG(DISTINCT local_nombre, ', ' ORDER BY local_nombre) AS locales,
			       MODE() WITHIN GROUP (ORDER BY servicio) AS servicio,
			       COUNT(*)::int AS cantidad,
			       COUNT(DISTINCT cliente)::int AS clientes_distintos,
			       COALESCE(SUM(minutos), 0)::float8 AS minutos_atendidos,
			       AVG(minutos)::float8 AS duracion_promedio_min,
			       MAX(fecha_atencion) AS ultima_atencion
			FROM base WHERE fecha_atencion >= $%[3]d
			GROUP BY persona_clave, servicio_clave
		),
		anterior AS (
			SELECT persona_clave, servicio_clave, COUNT(*)::int AS cantidad
			FROM base WHERE fecha_atencion < $%[3]d
			GROUP BY persona_clave, servicio_clave
		),
		filas AS (
			SELECT x.*,
			       ROUND(x.cantidad * 100.0 / x.total_persona, 1)::float8 AS participacion_pct,
			       CASE WHEN x.cantidad_anterior > 0
			            THEN ROUND((x.cantidad - x.cantidad_anterior) * 100.0 / x.cantidad_anterior, 1)::float8 END AS variacion_pct
			FROM (
				SELECT ac.*, COALESCE(an.cantidad, 0) AS cantidad_anterior,
				       (SUM(ac.cantidad) OVER (PARTITION BY ac.persona_clave))::int AS total_persona
				FROM actual ac
				LEFT JOIN anterior an ON an.persona_clave = ac.persona_clave AND an.servicio_clave = ac.servicio_clave
			) x
		)`, atencionesPersonalBaseSQL, base.where(), desde)
	return cte + " SELECT " + columnasSQL + " FROM filas f WHERE TRUE" + post.where(), post.args
}

// ServiciosPorPersonal devuelve una pagina de la tabla persona × servicio del periodo y el total de filas.
// Por defecto ordena por persona y, dentro de cada persona, del servicio que mas realizo al que menos.
func (r *RRHHRepo) ServiciosPorPersonal(f FiltroServiciosPersonal, contar bool) ([]ServicioPersonalFila, int, error) {
	consulta, args := serviciosPersonalSQL(f)
	orden := pagination.Sort{Key: f.OrdenarPor, Desc: f.OrdenDesc}.OrderBy(ServiciosPersonalOrdenables,
		textoOrden("f.nombre")+" ASC, f.persona_clave ASC, f.cantidad DESC, "+textoOrden("f.servicio")+" ASC, f.servicio_clave ASC",
		"f.persona_clave", "f.servicio_clave")
	sel := conColumnas(consulta, "f.*") + " ORDER BY " + orden
	if f.Limit > 0 {
		sel += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	if f.Offset > 0 {
		sel += fmt.Sprintf(" OFFSET %d", f.Offset)
	}
	out := []ServicioPersonalFila{}
	if err := r.db.Select(&out, sel, args...); err != nil {
		return nil, 0, fmt.Errorf("error al leer servicios por personal: %w", err)
	}
	total := 0
	if contar {
		if err := r.db.Get(&total, conColumnas(consulta, "COUNT(*)"), args...); err != nil {
			return nil, 0, fmt.Errorf("error al contar servicios por personal: %w", err)
		}
	}
	return out, total, nil
}

// ─── Atenciones de una persona ───────────────────────────────────────────────

// FiltroAtencionesPersona filtra las atenciones de una persona en un periodo.
type FiltroAtencionesPersona struct {
	Desde, Hasta time.Time
	LocalID      *int
	// PersonaClave es obligatoria.
	PersonaClave  string
	ServicioClave string
	// Busqueda parcial por cliente o servicio.
	Busqueda   string
	OrdenarPor string
	OrdenDesc  bool
	Limit      int
	Offset     int
}

// AtencionPersonaFila es una atencion de la persona, con su reserva y cliente.
type AtencionPersonaFila struct {
	AtencionID    int       `db:"atencion_id"`
	ReservaID     int       `db:"reserva_id"`
	Fecha         time.Time `db:"fecha_atencion"`
	HoraInicio    *string   `db:"hora_inicio"`
	HoraFin       *string   `db:"hora_fin"`
	Minutos       *float64  `db:"minutos"`
	ClienteID     *int      `db:"cliente_id"`
	ClienteNombre string    `db:"cliente_nombre"`
	Servicio      string    `db:"servicio"`
	ServicioClave string    `db:"servicio_clave"`
	LocalID       *int      `db:"local_id"`
	LocalNombre   string    `db:"local_nombre"`
	RegistradoPor string    `db:"registrado_por"`
}

// AtencionesPersonaOrdenables son las columnas por las que se puede ordenar (ordenar_por).
var AtencionesPersonaOrdenables = pagination.Columns{
	"fecha":          "b.fecha_atencion",
	"cliente_nombre": textoOrden("b.cliente_nombre"),
	"servicio":       textoOrden("b.servicio"),
	"minutos":        "b.minutos",
	"local_nombre":   textoOrden("b.local_nombre"),
}

func atencionesPersonaSQL(f FiltroAtencionesPersona) (string, []any) {
	w := &sqlArgs{}
	w.add("a.fecha_atencion >= $%d", f.Desde)
	w.add("a.fecha_atencion <= $%d", f.Hasta)
	if f.LocalID != nil {
		w.add("a.local_id = $%d", *f.LocalID)
	}
	filtroPersonaSQL(f.PersonaClave, w.add)
	post := &sqlArgs{args: w.args}
	if f.ServicioClave != "" {
		post.add("b.servicio_clave = $%d", f.ServicioClave)
	}
	if q := textoAtencionNormalizado(f.Busqueda); q != "" {
		post.args = append(post.args, "%"+q+"%")
		n := len(post.args)
		post.conds = append(post.conds, fmt.Sprintf("(%s LIKE $%d OR %s LIKE $%d)",
			textoBusquedaAtencion("b.cliente_nombre"), n, textoBusquedaAtencion("b.servicio"), n))
	}
	return "SELECT " + columnasSQL + " FROM (" + atencionesPersonalBaseSQL + w.where() + ") b WHERE TRUE" + post.where(), post.args
}

// AtencionesDePersona devuelve una pagina de las atenciones de la persona y el total.
// Por defecto, de la mas reciente a la mas antigua.
func (r *RRHHRepo) AtencionesDePersona(f FiltroAtencionesPersona, contar bool) ([]AtencionPersonaFila, int, error) {
	if !ValidarPersonaClave(f.PersonaClave) {
		return nil, 0, fmt.Errorf("persona invalida")
	}
	consulta, args := atencionesPersonaSQL(f)
	orden := pagination.Sort{Key: f.OrdenarPor, Desc: f.OrdenDesc}.OrderBy(AtencionesPersonaOrdenables,
		"b.fecha_atencion DESC, b.hora_inicio DESC NULLS LAST, b.atencion_id DESC", "b.atencion_id")
	sel := conColumnas(consulta, `b.atencion_id, b.reserva_id, b.fecha_atencion,
		TO_CHAR(b.hora_inicio, 'HH24:MI') AS hora_inicio, TO_CHAR(b.hora_fin, 'HH24:MI') AS hora_fin, b.minutos,
		b.cliente_id, b.cliente_nombre, b.servicio, b.servicio_clave, b.local_id, b.local_nombre, b.registrado_por`) + " ORDER BY " + orden
	if f.Limit > 0 {
		sel += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	if f.Offset > 0 {
		sel += fmt.Sprintf(" OFFSET %d", f.Offset)
	}
	out := []AtencionPersonaFila{}
	if err := r.db.Select(&out, sel, args...); err != nil {
		return nil, 0, fmt.Errorf("error al leer atenciones de la persona: %w", err)
	}
	total := 0
	if contar {
		if err := r.db.Get(&total, conColumnas(consulta, "COUNT(*)"), args...); err != nil {
			return nil, 0, fmt.Errorf("error al contar atenciones de la persona: %w", err)
		}
	}
	return out, total, nil
}
