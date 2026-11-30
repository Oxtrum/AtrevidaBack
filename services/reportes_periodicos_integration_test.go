package services

// Reportes periodicos contra una BD real (ver la cabecera de trastienda_integration_test.go). Usa fechas antiguas
// propias (febrero de 2024) para no mezclarse con los datos de otras pruebas.
//
//	TRASTIENDA_TEST_DB=atrevida_migtest go test ./services -run TrastiendaReportes -v

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"atrevida-agenda-api/models"
	"atrevida-agenda-api/reportespdf"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

func lineaResultado(t *testing.T, rep *models.ReportePeriodico, clave string) models.LineaResultado {
	t.Helper()
	for _, l := range rep.EstadoResultados {
		if l.Clave == clave {
			return l
		}
	}
	t.Fatalf("falta la linea %s", clave)
	return models.LineaResultado{}
}

func participacion(partes []models.Participacion, clave string) float64 {
	for _, p := range partes {
		if p.Clave == clave {
			return p.Valor
		}
	}
	return 0
}

func TestTrastiendaReportesPeriodicosConDatosReales(t *testing.T) {
	e := setupCuenta(t)
	const fechas = `'2024-02-07','2024-02-13','2024-02-14'`
	mustExec(t, e.db, `DELETE FROM detalle_pagos WHERE pago_id IN (SELECT id FROM pagos WHERE (fecha_creacion AT TIME ZONE 'America/La_Paz')::date IN (`+fechas+`))`)
	mustExec(t, e.db, `DELETE FROM pago_aplicaciones WHERE pago_id IN (SELECT id FROM pagos WHERE (fecha_creacion AT TIME ZONE 'America/La_Paz')::date IN (`+fechas+`))`)
	mustExec(t, e.db, `DELETE FROM pagos WHERE (fecha_creacion AT TIME ZONE 'America/La_Paz')::date IN (`+fechas+`)`)
	mustExec(t, e.db, `DELETE FROM atenciones WHERE fecha_atencion IN (`+fechas+`)`)
	mustExec(t, e.db, `DELETE FROM movimientos_financieros WHERE fecha IN (`+fechas+`)`)

	pago := func(cuando string, total float64, tipo string, abono, ajuste bool) int {
		var id int
		var motivo *string
		if ajuste {
			m := "Saldo previo"
			motivo = &m
		}
		if err := e.db.Get(&id, `INSERT INTO pagos (local_id, local_nombre, cliente_id, cliente_nombre, cliente_nit, subtotal, descuento,
			total_final, estado, tipo_pago, nombre_cajero, activo, es_abono, es_ajuste, motivo_ajuste, fecha_creacion)
			VALUES ($1, $2, $3, 'Cuenta Prueba', '', $4, 0, $4, 'PAGADO', $5, 'Prueba', TRUE, $6, $7, $8, $9::timestamptz)
			RETURNING id`, e.localID, e.localName, e.clienteID, total, tipo, abono, ajuste, motivo, cuando); err != nil {
			t.Fatal(err)
		}
		return id
	}
	venta := pago("2024-02-14T12:00:00-04:00", 100, "efectivo", false, false)
	mustExec(t, e.db, `INSERT INTO detalle_pagos (pago_id, servicio_id, servicio, precio_unitario, cantidad, subtotal)
		VALUES ($1, (SELECT id FROM servicios ORDER BY id LIMIT 1), 'Servicio del reporte', 100, 1, 100)`, venta)
	// 21:30 en La Paz ya es el dia siguiente en UTC: igual es del 14.
	pago("2024-02-14T21:30:00-04:00", 40, "qr", false, false)
	pago("2024-02-14T15:00:00-04:00", 50, "qr", true, false)
	pago("2024-02-14T16:00:00-04:00", 300, "ajuste", true, true)
	pago("2024-02-13T12:00:00-04:00", 80, "efectivo", false, false)

	var categoria int
	if err := e.db.Get(&categoria, `SELECT id FROM categorias_financieras ORDER BY id LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.db, `INSERT INTO movimientos_financieros (naturaleza, clase, categoria_id, local_id, local_nombre, fecha, monto, estado)
		VALUES ('EGRESO', 'VARIABLE', $1, $2, $3, '2024-02-14', 30, 'PAGADO'),
		       ('EGRESO', 'FIJO', $1, $2, $3, '2024-02-14', 10, 'PENDIENTE')`, categoria, e.localID, e.localName)

	// Una atencion de una empleada de RRHH con planilla, de un servicio con precio de catalogo.
	servicio := e.nuevoServicio("ServicioReporte", nil)
	mustExec(t, e.db, `UPDATE servicios SET costo = 120, costo_variable = FALSE WHERE nombre = $1`, servicio)
	var empleado int
	if err := e.db.Get(&empleado, `INSERT INTO empleados (nombre, apellido, sueldo_base, fecha_ingreso, local_id, aplica_aportes)
		VALUES ('Empleada', $1, 3000, '2024-01-01', $2, FALSE) RETURNING id`, e.sufijo, e.localID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.db, `INSERT INTO planillas (empleado_id, periodo, fecha_pago, sueldo_base, total_ganado, neto_pagar, costo_empresa)
		VALUES ($1, '2024-02-01', '2024-02-29', 3000, 3000, 3000, 2900)`, empleado)
	var reserva int
	if err := e.db.Get(&reserva, `INSERT INTO reservas (local_id, local_nombre, tipo_espacio, fecha, hora_desde, hora_hasta, cliente,
		estado, servicio_nombre, servicio_confirmado, cliente_id)
		VALUES ($1, $2, 'M', '2024-02-14', '10:00', '11:00', 'Cuenta Prueba', 'COMPLETADO', $3, $3, $4) RETURNING id`,
		e.localID, e.localName, servicio, e.clienteID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.db, `INSERT INTO atenciones (reserva_id, empleado_id, empleado_nombre, fecha_atencion, hora_inicio, hora_fin, local_id, lugar)
		VALUES ($1, $2, 'Empleada', '2024-02-14', '10:00', '11:00', $3, 'Cabina')`, reserva, empleado, e.localID)

	// Un cliente que solo tiene una reserva cancelada no tiene primera actividad: no debe romper la lectura.
	var soloCancelo int
	if err := e.db.Get(&soloCancelo, `INSERT INTO clientes (nombre, apellido, numero_telefono) VALUES ('Cancelo', 'Prueba', $1) RETURNING id`,
		e.sufijo[len(e.sufijo)-8:]); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.db, `INSERT INTO reservas (local_id, local_nombre, tipo_espacio, fecha, hora_desde, hora_hasta, cliente, estado, servicio_nombre, cliente_id)
		VALUES ($1, $2, 'M', '2024-02-14', '12:00', '13:00', 'Cancelo', 'CANCELADO', $3, $4)`, e.localID, e.localName, servicio, soloCancelo)

	svc := NewReportesPeriodicosService(pgsqlrepo.NewReportesDatosRepo(e.db), e.cfgSvc)
	t0 := time.Now()
	rep, err := svc.GenerarReporte("diario", "2024-02-14")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("reporte diario armado en %v", time.Since(t0))

	// Dinero: 100 + 40 (de noche) + 50 de cobro a cuenta; los 300 del ajuste no son ingreso.
	ventas := lineaResultado(t, rep, "ingresos_ventas")
	if ventas.Valor != 190 || ventas.Comparaciones[0].Valor != 80 {
		t.Fatalf("ventas = %v, dia anterior = %v (quiero 190 y 80)", ventas.Valor, ventas.Comparaciones[0].Valor)
	}
	if v := lineaResultado(t, rep, "egresos_variables").Valor; v != 30 {
		t.Fatalf("egresos variables = %v", v)
	}
	if p := participacion(rep.Ingresos.PorLinea, "servicios"); p != 100 {
		t.Fatalf("servicios = %v (%+v)", p, rep.Ingresos.PorLinea)
	}
	if p := participacion(rep.Ingresos.PorLinea, "cobros_cuenta"); p != 50 {
		t.Fatalf("cobros a cuenta = %v", p)
	}
	if p := participacion(rep.Ingresos.PorLinea, "otros"); p != 40 {
		t.Fatalf("otros (cobro sin detalle) = %v", p)
	}
	if efectivo, qr := participacion(rep.Ingresos.PorMetodo, "efectivo"), participacion(rep.Ingresos.PorMetodo, "qr"); efectivo != 100 || qr != 90 {
		t.Fatalf("por metodo: efectivo %v qr %v (el ajuste no es un metodo)", efectivo, qr)
	}

	// Los egresos coinciden con el reporte financiero del panel (mismas reglas).
	agregado, err := e.finRepo.Agregado(dia("2024-02-14"), dia("2024-02-14"), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if lineaResultado(t, rep, "egresos_total").Valor != agregado.EgresosFijos+agregado.EgresosVariables {
		t.Fatalf("egresos %v vs panel %+v", lineaResultado(t, rep, "egresos_total").Valor, agregado)
	}

	// Personal: produccion al precio de catalogo y costo de la planilla de febrero (2900 / 29 dias = 100).
	var persona *models.PersonaPeriodo
	for i := range rep.Personal.Ranking {
		if strings.Contains(rep.Personal.Ranking[i].Nombre, e.sufijo) {
			persona = &rep.Personal.Ranking[i]
		}
	}
	if persona == nil || persona.Produccion != 120 || persona.CostoLaboral == nil || *persona.CostoLaboral != 100 ||
		persona.ProduccionSobreCosto == nil || *persona.ProduccionSobreCosto != 1.2 || persona.MinutosAtendidos != 60 {
		t.Fatalf("persona = %+v", persona)
	}
	if len(rep.Servicios) == 0 || rep.Servicios[0].Servicio != servicio || rep.Servicios[0].Produccion != 120 {
		t.Fatalf("servicios = %+v", rep.Servicios)
	}
	pendientes := false
	for _, h := range rep.Hallazgos {
		pendientes = pendientes || strings.Contains(h.Texto, "egresos pendientes")
	}
	if !pendientes {
		t.Fatalf("hallazgos = %+v", rep.Hallazgos)
	}

	// Sin datos personales de clientes en el JSON.
	js, err := json.Marshal(rep)
	if err != nil || strings.Contains(string(js), "Cuenta Prueba") {
		t.Fatalf("el JSON no debe nombrar clientes (err=%v)", err)
	}
	if _, err := reportespdf.Generar(rep); err != nil {
		t.Fatal(err)
	}

	for _, tipo := range []string{"semanal", "mensual"} {
		r, err := svc.GenerarReporte(tipo, "2024-02-14")
		if err != nil {
			t.Fatalf("%s: %v", tipo, err)
		}
		if _, err := reportespdf.Generar(r); err != nil {
			t.Fatalf("%s pdf: %v", tipo, err)
		}
	}
}

func TestTrastiendaReportesEnviadosReclamaUnaSolaVez(t *testing.T) {
	e := setupCuenta(t)
	repo := pgsqlrepo.NewReportesEnviadosRepo(e.db)
	desde := time.Date(2024, 2, 14, 0, 0, 0, 0, time.UTC)
	mustExec(t, e.db, `DELETE FROM reportes_enviados WHERE desde = $1`, desde)

	id, estado, err := repo.ReclamarAutomatico("diario", desde, desde, "a@b.c", false)
	if err != nil || estado != pgsqlrepo.ReclamoOtorgado {
		t.Fatalf("primer reclamo: estado=%v err=%v", estado, err)
	}
	if _, estado, _ := repo.ReclamarAutomatico("diario", desde, desde, "a@b.c", false); estado != pgsqlrepo.ReclamoEnCurso {
		t.Fatalf("mientras se envia, otro proceso no puede reclamarlo: %v", estado)
	}
	if err := repo.MarcarError(id, "fallo de prueba"); err != nil {
		t.Fatal(err)
	}
	id2, estado, err := repo.ReclamarAutomatico("diario", desde, desde, "a@b.c", false)
	if err != nil || estado != pgsqlrepo.ReclamoOtorgado || id2 != id {
		t.Fatalf("tras un error se reintenta sobre el mismo registro: id=%d/%d estado=%v err=%v", id2, id, estado, err)
	}
	if err := repo.MarcarEnviado(id); err != nil {
		t.Fatal(err)
	}
	if _, estado, _ := repo.ReclamarAutomatico("diario", desde, desde, "a@b.c", false); estado != pgsqlrepo.ReclamoYaEnviado {
		t.Fatalf("ya enviado: no se reenvia (%v)", estado)
	}
	if _, estado, _ := repo.ReclamarAutomatico("diario", desde, desde, "a@b.c", true); estado != pgsqlrepo.ReclamoOtorgado {
		t.Fatalf("forzado: se reenvia (%v)", estado)
	}
	manual, err := repo.RegistrarManual("diario", desde, desde, "a@b.c", nil)
	if err != nil || manual == id {
		t.Fatalf("manual: id=%d err=%v", manual, err)
	}
	var intentos int
	if err := e.db.Get(&intentos, `SELECT intentos FROM reportes_enviados WHERE id = $1`, id); err != nil || intentos != 3 {
		t.Fatalf("intentos = %d err=%v", intentos, err)
	}
}
