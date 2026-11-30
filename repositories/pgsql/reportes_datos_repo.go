package pgsql

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// ReportesDatosRepo lee, en una sola transaccion de solo lectura, todo lo que necesitan los reportes periodicos
// (diario, semanal y mensual). Son pocas consultas que traen filas de todo el lapso del reporte; los totales de cada
// periodo, comparacion, local y persona se calculan en memoria. Asi el reporte usa una sola conexion y tarda lo
// mismo con uno o con muchos locales y comparaciones.
//
// Los cobros se asignan al dia de la zona horaria del negocio (un cobro a las 21:30 en La Paz es de ese dia).
type ReportesDatosRepo struct {
	db *sqlx.DB
}

func NewReportesDatosRepo(db *sqlx.DB) *ReportesDatosRepo { return &ReportesDatosRepo{db: db} }

// PagoReporteFila es un cobro PAGADO activo (sin ajustes de saldo) con su dia en la zona del negocio.
type PagoReporteFila struct {
	ID        int       `db:"id"`
	Dia       time.Time `db:"dia"`
	LocalID   *int      `db:"local_id"`
	ClienteID *int      `db:"cliente_id"`
	Total     float64   `db:"total"`
	Descuento float64   `db:"descuento"`
	TipoPago  string    `db:"tipo_pago"`
	EsAbono   bool      `db:"es_abono"`
}

// LineaVentaFila es una linea del detalle de un cobro, con su parte del descuento.
type LineaVentaFila struct {
	PagoID int `db:"pago_id"`
	// Tipo: SERVICIO, PAQUETE, INSUMO u OTRO.
	Tipo      string  `db:"tipo"`
	Concepto  string  `db:"concepto"`
	Cantidad  int     `db:"cantidad"`
	Subtotal  float64 `db:"subtotal"`
	Descuento float64 `db:"descuento"`
}

// MovimientoReporteFila es un movimiento financiero no anulado.
type MovimientoReporteFila struct {
	Fecha      time.Time `db:"fecha"`
	LocalID    *int      `db:"local_id"`
	Naturaleza string    `db:"naturaleza"`
	Clase      string    `db:"clase"`
	Estado     string    `db:"estado"`
	Monto      float64   `db:"monto"`
	Categoria  string    `db:"categoria"`
}

// AtencionValorFila es una atencion activa con el valor del servicio que se presto.
type AtencionValorFila struct {
	Fecha        time.Time `db:"fecha_atencion"`
	LocalID      *int      `db:"local_id"`
	LocalNombre  string    `db:"local_nombre"`
	EmpleadoID   *int      `db:"empleado_id"`
	Nombre       string    `db:"nombre"`
	Cargo        *string   `db:"cargo"`
	PersonaClave string    `db:"persona_clave"`
	Servicio     string    `db:"servicio"`
	// ServicioClave agrupa las variantes de escritura del servicio ("x" = sin servicio).
	ServicioClave string `db:"servicio_clave"`
	// Minutos entre hora_inicio y hora_fin; nil si falta alguna.
	Minutos *float64 `db:"minutos"`
	// Minutos que el catalogo asigna al servicio; nil si no se conoce.
	MinutosServicio *float64 `db:"minutos_servicio"`
	Cliente         string   `db:"cliente"`
	// Valor del servicio: precio de la reserva, precio por sesion del paquete o precio de catalogo; nil si no hay.
	Valor *float64 `db:"valor"`
}

// ReservaReporteFila es una reserva activa del lapso.
type ReservaReporteFila struct {
	Fecha     time.Time `db:"fecha"`
	LocalID   *int      `db:"local_id"`
	ClienteID *int      `db:"cliente_id"`
	Estado    string    `db:"estado"`
	Motivo    string    `db:"motivo"`
}

// PlanillaCostoFila es el costo para la empresa de una planilla de sueldo de un mes.
type PlanillaCostoFila struct {
	EmpleadoID   int       `db:"empleado_id"`
	Periodo      time.Time `db:"periodo"`
	CostoEmpresa float64   `db:"costo_empresa"`
}

// EmpleadoCostoFila son los datos para estimar el costo de un empleado sin planilla.
type EmpleadoCostoFila struct {
	ID            int        `db:"id"`
	SueldoBase    float64    `db:"sueldo_base"`
	AplicaAportes bool       `db:"aplica_aportes"`
	FechaIngreso  time.Time  `db:"fecha_ingreso"`
	FechaBaja     *time.Time `db:"fecha_baja"`
}

// ConsumoInsumoFila es el costo de los insumos consumidos un dia en un local.
type ConsumoInsumoFila struct {
	Dia     time.Time `db:"dia"`
	LocalID *int      `db:"local_id"`
	Costo   float64   `db:"costo"`
}

// DatosReporte son las filas del lapso del reporte y los saldos de hoy.
type DatosReporte struct {
	Locales     []LocalBasico
	Pagos       []PagoReporteFila
	Lineas      []LineaVentaFila
	Movimientos []MovimientoReporteFila
	Atenciones  []AtencionValorFila
	Reservas    []ReservaReporteFila
	// PrimeraActividad: dia del primer cobro o de la primera cita completada de cada cliente con actividad.
	PrimeraActividad map[int]time.Time
	Planillas        []PlanillaCostoFila
	Empleados        []EmpleadoCostoFila
	Consumos         []ConsumoInsumoFila
	// Hoy: lo que los clientes deben (descontado su saldo a favor), cuantos deben y el saldo a favor total.
	PorCobrar      float64
	ClientesDeben  int
	SaldoAFavor    float64
	ValorStock     float64
	ItemsBajoStock int
}

// precioServicioSQL busca el precio de catalogo del servicio de la atencion (misma clave que el reporte de personal),
// prefiriendo el del local de la atencion. Los servicios de costo variable no tienen precio fijo.
var precioServicioSQL = fmt.Sprintf(`
		LEFT JOIN LATERAL (
			SELECT sv.costo AS precio
			FROM servicios sv
			WHERE 's:' || TRANSLATE(LOWER(REGEXP_REPLACE(BTRIM(sv.nombre), '\s+', ' ', 'g')), %[1]s, 'aeiouun') = %[2]s
			  AND sv.costo_variable IS NOT TRUE AND sv.costo > 0
			ORDER BY EXISTS (SELECT 1 FROM servicio_local sl WHERE sl.servicio_id = sv.id AND sl.local_id = a.local_id) DESC,
			         sv.activo DESC, sv.id
			LIMIT 1
		) sp ON TRUE`, acentosSQL, servicioClaveSQL)

var atencionesValorSQL = fmt.Sprintf(`
		SELECT a.fecha_atencion, a.local_id,
		       COALESCE(l.nombre, NULLIF(BTRIM(a.lugar), ''), 'Sin local') AS local_nombre,
		       a.empleado_id,
		       COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', e.nombre, e.apellido)), ''), BTRIM(a.empleado_nombre)) AS nombre,
		       e.cargo, %[1]s AS persona_clave, %[2]s AS servicio, %[5]s AS servicio_clave,
		       CASE WHEN a.hora_inicio IS NOT NULL AND a.hora_fin IS NOT NULL
		            THEN (EXTRACT(EPOCH FROM (a.hora_fin - a.hora_inicio)) / 60)::float8 END AS minutos,
		       sd.minutos::float8 AS minutos_servicio,
		       COALESCE('c' || r.cliente_id::text, 't' || NULLIF(BTRIM(r.numero_telefono), ''), 'r' || r.id::text) AS cliente,
		       COALESCE(r.precio, pl.precio_total / NULLIF(pl.sesiones_totales, 0), sp.precio)::float8 AS valor
		FROM atenciones a
		JOIN reservas r ON r.id = a.reserva_id
		LEFT JOIN planes pl ON pl.id = r.plan_id
		LEFT JOIN empleados e ON e.id = a.empleado_id
		LEFT JOIN locales l ON l.id = a.local_id%[3]s%[4]s
		WHERE a.activo = TRUE AND a.fecha_atencion BETWEEN $1::date AND $2::date
		ORDER BY a.fecha_atencion, a.id`, personaClaveSQL, servicioTextoSQL, duracionServicioSQL, precioServicioSQL, servicioClaveSQL)

// rangoPagosSQL filtra cobros por dia de la zona del negocio ($1 y $2 son fechas, $3 la zona). Usa la columna sin
// transformar para aprovechar los indices.
const rangoPagosSQL = `p.fecha_creacion >= ($1::date)::timestamp AT TIME ZONE $3
		  AND p.fecha_creacion < (($2::date) + 1)::timestamp AT TIME ZONE $3`

// Cargar lee las filas de desde a hasta (fechas del negocio, incluidas) y los saldos de hoy, en una transaccion de
// solo lectura con una foto consistente de la base.
func (r *ReportesDatosRepo) Cargar(ctx context.Context, desde, hasta time.Time, zona string) (*DatosReporte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := r.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la lectura del reporte: %w", err)
	}
	defer tx.Rollback()

	d, h := desde.Format("2006-01-02"), hasta.Format("2006-01-02")
	out := &DatosReporte{PrimeraActividad: map[int]time.Time{}}
	leer := func(destino interface{}, que, consulta string, args ...interface{}) error {
		if err := tx.SelectContext(ctx, destino, consulta, args...); err != nil {
			return fmt.Errorf("no se pudieron leer %s para el reporte: %w", que, err)
		}
		return nil
	}

	if err := leer(&out.Locales, "los locales", `SELECT id, nombre FROM locales WHERE activo = TRUE ORDER BY nombre`); err != nil {
		return nil, err
	}
	// Mismas reglas que las ventas del reporte financiero: pagos activos, PAGADO y sin ajustes de saldo.
	if err := leer(&out.Pagos, "los cobros", `
		SELECT p.id, (p.fecha_creacion AT TIME ZONE $3)::date AS dia, p.local_id, p.cliente_id,
		       p.total_final::float8 AS total, p.descuento::float8 AS descuento,
		       COALESCE(NULLIF(BTRIM(p.tipo_pago), ''), 'sin_tipo') AS tipo_pago, p.es_abono
		FROM pagos p
		WHERE p.activo = TRUE AND p.es_ajuste = FALSE AND p.estado = 'PAGADO' AND `+rangoPagosSQL, d, h, zona); err != nil {
		return nil, err
	}
	if err := leer(&out.Lineas, "el detalle de los cobros", fmt.Sprintf(`
		SELECT dp.pago_id, %s AS tipo, BTRIM(dp.servicio) AS concepto, dp.cantidad, dp.subtotal::float8 AS subtotal,
		       ROUND(CASE WHEN p.subtotal > 0 THEN p.descuento * dp.subtotal / p.subtotal ELSE 0 END, 2)::float8 AS descuento
		FROM detalle_pagos dp
		JOIN pagos p ON p.id = dp.pago_id
		WHERE p.activo = TRUE AND p.es_ajuste = FALSE AND p.estado = 'PAGADO' AND `+rangoPagosSQL, tipoLineaSQL), d, h, zona); err != nil {
		return nil, err
	}
	// Mismas reglas que el reporte financiero: los anulados nunca cuentan.
	if err := leer(&out.Movimientos, "los movimientos financieros", `
		SELECT m.fecha, m.local_id, m.naturaleza, COALESCE(m.clase, '') AS clase, m.estado, m.monto::float8 AS monto,
		       COALESCE(c.nombre, 'Sin categoría') AS categoria
		FROM movimientos_financieros m
		LEFT JOIN categorias_financieras c ON c.id = m.categoria_id
		WHERE m.fecha BETWEEN $1::date AND $2::date AND m.estado <> 'ANULADO'`, d, h); err != nil {
		return nil, err
	}
	if err := leer(&out.Atenciones, "las atenciones", atencionesValorSQL, d, h); err != nil {
		return nil, err
	}
	if err := leer(&out.Reservas, "las reservas", `
		SELECT r.fecha, r.local_id, r.cliente_id, UPPER(COALESCE(r.estado, '')) AS estado,
		       COALESCE(r.motivo_cancelacion_tipo, '') AS motivo
		FROM reservas r
		WHERE r.activo = TRUE AND r.fecha BETWEEN $1::date AND $2::date`, d, h); err != nil {
		return nil, err
	}

	// Primera actividad (primer cobro o primera cita completada) de los clientes con movimiento en el lapso.
	var primeras []struct {
		ClienteID int `db:"cliente_id"`
		// Dia es nil si el cliente solo tiene reservas sin completar (nunca pago ni completo una cita).
		Dia *time.Time `db:"dia"`
	}
	if err := leer(&primeras, "la primera actividad de los clientes", `
		WITH activos AS (
			SELECT DISTINCT p.cliente_id FROM pagos p
			WHERE p.cliente_id IS NOT NULL AND p.activo = TRUE AND p.es_ajuste = FALSE AND p.estado = 'PAGADO' AND `+rangoPagosSQL+`
			UNION
			SELECT DISTINCT r.cliente_id FROM reservas r
			WHERE r.cliente_id IS NOT NULL AND r.activo = TRUE AND r.fecha BETWEEN $1::date AND $2::date
		)
		SELECT a.cliente_id, LEAST(
		           (SELECT MIN((p.fecha_creacion AT TIME ZONE $3)::date) FROM pagos p
		            WHERE p.cliente_id = a.cliente_id AND p.activo = TRUE AND p.es_ajuste = FALSE AND p.estado = 'PAGADO'),
		           (SELECT MIN(r.fecha) FROM reservas r
		            WHERE r.cliente_id = a.cliente_id AND r.activo = TRUE AND UPPER(r.estado) = 'COMPLETADO')
		       ) AS dia
		FROM activos a`, d, h, zona); err != nil {
		return nil, err
	}
	for _, p := range primeras {
		if p.Dia != nil {
			out.PrimeraActividad[p.ClienteID] = *p.Dia
		}
	}

	// Por cobrar hoy: lo pendiente de los cargos menos el saldo a favor de cada cliente (como la lista "Con deuda").
	var saldos struct {
		PorCobrar     float64 `db:"por_cobrar"`
		ClientesDeben int     `db:"clientes_deben"`
		SaldoAFavor   float64 `db:"saldo_a_favor"`
	}
	if err := tx.GetContext(ctx, &saldos, `
		WITH pendiente AS (
			SELECT c.cliente_id, SUM(c.monto - COALESCE((SELECT SUM(a.monto) FROM pago_aplicaciones a
			                                             WHERE a.cargo_id = c.id AND a.anulado = FALSE), 0)) AS monto
			FROM cargos_cliente c WHERE c.anulado = FALSE GROUP BY c.cliente_id
		), favor AS (
			SELECT p.cliente_id, SUM(p.total_final - COALESCE((SELECT SUM(a.monto) FROM pago_aplicaciones a
			                                                   WHERE a.pago_id = p.id AND a.anulado = FALSE), 0)) AS monto
			FROM pagos p
			WHERE p.es_abono = TRUE AND p.activo = TRUE AND p.estado = 'PAGADO' AND p.cliente_id IS NOT NULL
			GROUP BY p.cliente_id
		), neto AS (
			SELECT COALESCE(pe.cliente_id, f.cliente_id) AS cliente_id,
			       COALESCE(pe.monto, 0) - COALESCE(f.monto, 0) AS deuda, GREATEST(COALESCE(f.monto, 0), 0) AS favor
			FROM pendiente pe FULL OUTER JOIN favor f ON f.cliente_id = pe.cliente_id
		)
		SELECT COALESCE(SUM(deuda) FILTER (WHERE deuda >= 0.01), 0)::float8 AS por_cobrar,
		       COUNT(*) FILTER (WHERE deuda >= 0.01) AS clientes_deben,
		       COALESCE(SUM(GREATEST(-deuda, 0)), 0)::float8 AS saldo_a_favor
		FROM neto`); err != nil {
		return nil, fmt.Errorf("no se pudo leer lo que deben los clientes: %w", err)
	}
	out.PorCobrar, out.ClientesDeben, out.SaldoAFavor = saldos.PorCobrar, saldos.ClientesDeben, saldos.SaldoAFavor

	// Costo del personal: planillas de sueldo (no aguinaldo) de los meses del lapso y datos para estimar las que faltan.
	if err := leer(&out.Planillas, "las planillas", `
		SELECT empleado_id, periodo, costo_empresa::float8 AS costo_empresa
		FROM planillas
		WHERE estado <> 'ANULADO' AND tipo = 'SUELDO' AND periodo BETWEEN date_trunc('month', $1::date)::date AND $2::date`, d, h); err != nil {
		return nil, err
	}
	if err := leer(&out.Empleados, "los empleados", `
		SELECT id, sueldo_base::float8 AS sueldo_base, aplica_aportes, fecha_ingreso, fecha_baja FROM empleados`); err != nil {
		return nil, err
	}

	// Insumos consumidos (servicios y ventas, netos de reversiones), con las reglas del reporte financiero.
	if err := leer(&out.Consumos, "el consumo de insumos", `
		SELECT (m.creado_en AT TIME ZONE $3)::date AS dia, m.local_id,
		       SUM(CASE WHEN m.tipo IN ('SALIDA_SERVICIO', 'SALIDA_VENTA') THEN m.cantidad ELSE -m.cantidad END
		           * COALESCE(m.costo_unitario, i.costo_referencia, 0))::float8 AS costo
		FROM inventario_movimientos m JOIN inventario_items i ON i.id = m.item_id
		WHERE m.tipo IN ('SALIDA_SERVICIO', 'REVERSION_SERVICIO', 'SALIDA_VENTA', 'REVERSION_VENTA')
		  AND m.creado_en >= ($1::date)::timestamp AT TIME ZONE $3 AND m.creado_en < (($2::date) + 1)::timestamp AT TIME ZONE $3
		GROUP BY 1, 2`, d, h, zona); err != nil {
		return nil, err
	}
	var stock struct {
		Valor float64 `db:"valor"`
		Bajos int     `db:"bajos"`
	}
	if err := tx.GetContext(ctx, &stock, `
		SELECT
			(SELECT COALESCE(SUM(GREATEST(s.cantidad, 0) * COALESCE(i.costo_referencia, 0)), 0)
			 FROM inventario_stock s JOIN inventario_items i ON i.id = s.item_id WHERE i.activo = TRUE)::float8 AS valor,
			(SELECT COUNT(*) FROM inventario_items i
			 WHERE i.activo = TRUE AND COALESCE((SELECT SUM(s.cantidad) FROM inventario_stock s WHERE s.item_id = i.id), 0) <= i.stock_minimo) AS bajos`); err != nil {
		return nil, fmt.Errorf("no se pudo leer el inventario: %w", err)
	}
	out.ValorStock, out.ItemsBajoStock = stock.Valor, stock.Bajos
	return out, nil
}
