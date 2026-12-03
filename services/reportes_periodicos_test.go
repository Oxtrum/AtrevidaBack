package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

func ptrInt(v int) *int                  { return &v }
func ptrF(v float64) *float64            { return &v }
func ptrS(v string) *string              { return &v }
func rf(desde, hasta string) rangoFechas { return rangoFechas{dia(desde), dia(hasta)} }

// datosDeEjemplo: dos locales, cobros de dos dias, egresos, atenciones de dos personas y una planilla.
func datosDeEjemplo() *pgsqlrepo.DatosReporte {
	sm, pa := ptrInt(1), ptrInt(2)
	return &pgsqlrepo.DatosReporte{
		Locales: []pgsqlrepo.LocalBasico{{ID: 1, Nombre: "SAN MARTIN"}, {ID: 2, Nombre: "PASEO ARANJUEZ"}},
		Pagos: []pgsqlrepo.PagoReporteFila{
			{ID: 1, Dia: dia("2026-11-29"), LocalID: sm, ClienteID: ptrInt(10), Total: 180, Descuento: 20, TipoPago: "qr"},
			{ID: 2, Dia: dia("2026-11-29"), LocalID: pa, ClienteID: ptrInt(11), Total: 100, TipoPago: "efectivo", EsAbono: true},
			{ID: 3, Dia: dia("2026-11-29"), LocalID: sm, Total: 50, TipoPago: "efectivo"},
			{ID: 4, Dia: dia("2026-11-28"), LocalID: sm, ClienteID: ptrInt(10), Total: 200, TipoPago: "qr"},
		},
		Lineas: []pgsqlrepo.LineaVentaFila{
			{PagoID: 1, Tipo: "SERVICIO", Concepto: "Masaje", Cantidad: 1, Subtotal: 150, Descuento: 15},
			{PagoID: 1, Tipo: "INSUMO", Concepto: "Crema", Cantidad: 1, Subtotal: 50, Descuento: 5},
			// El pago 3 no tiene detalle: va a otros conceptos.
			{PagoID: 4, Tipo: "PAQUETE", Concepto: "Paquete: Relax", Cantidad: 1, Subtotal: 200},
		},
		Movimientos: []pgsqlrepo.MovimientoReporteFila{
			{Fecha: dia("2026-11-29"), LocalID: sm, Naturaleza: "EGRESO", Clase: "VARIABLE", Estado: "PAGADO", Monto: 40, Categoria: "Insumos"},
			{Fecha: dia("2026-11-29"), Naturaleza: "EGRESO", Clase: "FIJO", Estado: "PAGADO", Monto: 60, Categoria: "Alquiler"},
			{Fecha: dia("2026-11-29"), LocalID: sm, Naturaleza: "EGRESO", Clase: "FIJO", Estado: "PENDIENTE", Monto: 500, Categoria: "Sueldos"},
			{Fecha: dia("2026-11-29"), LocalID: pa, Naturaleza: "INGRESO", Estado: "PAGADO", Monto: 20, Categoria: "Otros"},
			{Fecha: dia("2026-11-29"), LocalID: sm, Naturaleza: "EGRESO", Clase: "VARIABLE", Estado: "ANULADO", Monto: 999, Categoria: "Insumos"},
		},
		Atenciones: []pgsqlrepo.AtencionValorFila{
			{Fecha: dia("2026-11-29"), LocalID: sm, LocalNombre: "SAN MARTIN", EmpleadoID: ptrInt(7), Nombre: "Ana Rojas", Cargo: ptrS("Masajista"),
				PersonaClave: "e7", Servicio: "Masaje", ServicioClave: "s:masaje", Minutos: ptrF(60), Cliente: "c10", Valor: ptrF(150)},
			{Fecha: dia("2026-11-29"), LocalID: sm, LocalNombre: "SAN MARTIN", EmpleadoID: ptrInt(7), Nombre: "Ana Rojas",
				PersonaClave: "e7", Servicio: "Masaje", ServicioClave: "s:masaje", Cliente: "c11", Valor: ptrF(150)},
			{Fecha: dia("2026-11-29"), LocalID: pa, LocalNombre: "PASEO ARANJUEZ", Nombre: "Lucia", PersonaClave: "nlucia",
				Servicio: "Facial", ServicioClave: "s:facial", Cliente: "c12", Valor: ptrF(100)},
			{Fecha: dia("2026-11-29"), LocalID: pa, LocalNombre: "PASEO ARANJUEZ", Nombre: "Lucia", PersonaClave: "nlucia",
				Servicio: "Sin precio", ServicioClave: "s:sin precio", Cliente: "c13"},
			{Fecha: dia("2026-11-28"), LocalID: sm, LocalNombre: "SAN MARTIN", EmpleadoID: ptrInt(7), Nombre: "Ana Rojas",
				PersonaClave: "e7", Servicio: "Masaje", ServicioClave: "s:masaje", Cliente: "c10", Valor: ptrF(150)},
		},
		Reservas: []pgsqlrepo.ReservaReporteFila{
			{Fecha: dia("2026-11-29"), LocalID: sm, ClienteID: ptrInt(10), Estado: "COMPLETADO"},
			{Fecha: dia("2026-11-29"), LocalID: sm, ClienteID: ptrInt(12), Estado: "CANCELADO", Motivo: "INASISTENCIA"},
		},
		PrimeraActividad: map[int]time.Time{10: dia("2026-10-01"), 11: dia("2026-11-29")},
		Planillas:        []pgsqlrepo.PlanillaCostoFila{{EmpleadoID: 7, Periodo: dia("2026-11-01"), CostoEmpresa: 3000}},
		Empleados:        []pgsqlrepo.EmpleadoCostoFila{{ID: 7, SueldoBase: 2500, AplicaAportes: true, FechaIngreso: dia("2025-01-01")}},
		PorCobrar:        300, ClientesDeben: 2, SaldoAFavor: 80,
	}
}

func TestFinanzasDeSumaSoloLoPagadoYRespetaElLocal(t *testing.T) {
	d := datosDeEjemplo()
	f := finanzasDe(d, rf("2026-11-29", "2026-11-29"), filtroLocal{})
	if f.ventas != 330 || f.otros != 20 || f.fijos != 60 || f.variables != 40 || f.pendientes != 500 || f.pagos != 3 {
		t.Fatalf("general = %+v", f)
	}
	if f.ingresos() != 350 || f.egresos() != 100 || f.utilidad() != 250 || f.margen() != 71.4 || f.ticket() != 110 {
		t.Fatalf("derivados: ingresos %v egresos %v utilidad %v margen %v ticket %v", f.ingresos(), f.egresos(), f.utilidad(), f.margen(), f.ticket())
	}
	sm := finanzasDe(d, rf("2026-11-29", "2026-11-29"), filtroLocal{ptrInt(1)})
	if sm.ventas != 230 || sm.fijos != 0 || sm.variables != 40 {
		t.Fatalf("San Martin = %+v (los egresos generales no son de ningun local)", sm)
	}
	if g := gastosGenerales(d, rf("2026-11-29", "2026-11-29")); g != 60 {
		t.Fatalf("gastos generales = %v", g)
	}
}

func TestMezclaPorLineaCuadraConLoCobrado(t *testing.T) {
	d := datosDeEjemplo()
	montos, _ := mezclaPorLinea(d, rf("2026-11-29", "2026-11-29"))
	// Pago 1: masaje 135 + crema 45; pago 2: cobro a cuenta 100; pago 3 sin detalle: 50 a otros.
	if montos["servicios"] != 135 || montos["productos"] != 45 || montos["cobros_cuenta"] != 100 || montos["otros"] != 50 {
		t.Fatalf("mezcla = %v", montos)
	}
	total := 0.0
	for _, v := range montos {
		total += v
	}
	if total != finanzasDe(d, rf("2026-11-29", "2026-11-29"), filtroLocal{}).ventas {
		t.Fatalf("la mezcla (%v) debe sumar lo cobrado", total)
	}
}

func TestCostoLaboralUsaLaPlanillaOElSueldoProrrateado(t *testing.T) {
	d := datosDeEjemplo()
	// Noviembre tiene planilla de 3000: un dia son 100.
	if c, ok := costoLaboral(d, 7, rf("2026-11-29", "2026-11-29"), 16.71); !ok || c != 100 {
		t.Fatalf("costo de un dia de noviembre = %v ok=%v", c, ok)
	}
	// Diciembre no tiene planilla: sueldo 2500 + 16,71 % de aporte = 2917,75 por 31 dias; una semana = 658,85.
	if c, _ := costoLaboral(d, 7, rf("2026-12-01", "2026-12-07"), 16.71); c != 658.85 {
		t.Fatalf("costo de una semana de diciembre = %v", c)
	}
	// Antes de su ingreso no cuesta nada.
	if c, _ := costoLaboral(d, 7, rf("2024-01-01", "2024-01-31"), 16.71); c != 0 {
		t.Fatalf("antes del ingreso = %v", c)
	}
	if _, ok := costoLaboral(d, 99, rf("2026-11-29", "2026-11-29"), 16.71); ok {
		t.Fatal("una persona que no esta en RRHH no tiene costo")
	}
}

func TestPersonalOrdenaPorAtencionesYDetallaServicios(t *testing.T) {
	d := datosDeEjemplo()
	// Lucia suma una atencion barata mas: con 3 contra 2 va primera aunque Ana haya producido mas dinero.
	d.Atenciones = append(d.Atenciones, pgsqlrepo.AtencionValorFila{Fecha: dia("2026-11-29"), LocalID: ptrInt(2), LocalNombre: "PASEO ARANJUEZ",
		Nombre: "Lucia", PersonaClave: "nlucia", Servicio: "Facial", ServicioClave: "s:facial", Cliente: "c14", Valor: ptrF(10)})
	_, ranking := personalDe(d, rf("2026-11-29", "2026-11-29"), rf("2026-11-28", "2026-11-28"), nil, 16.71)
	if len(ranking) != 2 || ranking[0].Nombre != "Lucia" || ranking[0].Atenciones != 3 || ranking[0].ParticipacionPct != 60 || ranking[1].Posicion != 2 {
		t.Fatalf("ranking = %+v", ranking)
	}
	lucia := ranking[0]
	if len(lucia.Servicios) != 2 || lucia.Servicios[0].Servicio != "Facial" || lucia.Servicios[0].Atenciones != 2 ||
		lucia.Servicios[0].ParticipacionPct != 66.7 || lucia.Servicios[1].Servicio != "Sin precio" || lucia.Servicios[1].Atenciones != 1 {
		t.Fatalf("servicios de Lucia = %+v", lucia.Servicios)
	}
}

func TestPersonalCalculaResumenYCosto(t *testing.T) {
	d := datosDeEjemplo()
	res, ranking := personalDe(d, rf("2026-11-29", "2026-11-29"), rf("2026-11-28", "2026-11-28"), nil, 16.71)
	if res.Atenciones != 4 || res.Produccion != 400 || res.AtencionesSinValor != 1 || res.Personas != 2 || res.AtencionesAnterior != 1 {
		t.Fatalf("resumen = %+v", res)
	}
	// Empate en atenciones: desempata el nombre.
	if len(ranking) != 2 || ranking[0].Nombre != "Ana Rojas" || ranking[0].Atenciones != 2 || ranking[0].ParticipacionPct != 50 {
		t.Fatalf("ranking = %+v", ranking)
	}
	if len(ranking[0].Servicios) != 1 || ranking[0].Servicios[0].Servicio != "Masaje" || ranking[0].Servicios[0].ParticipacionPct != 100 {
		t.Fatalf("servicios de Ana = %+v", ranking[0].Servicios)
	}
	ana := ranking[0]
	if ana.CostoLaboral == nil || *ana.CostoLaboral != 100 || ana.ProduccionSobreCosto == nil || *ana.ProduccionSobreCosto != 3 {
		t.Fatalf("Ana: costo %v ratio %v", ana.CostoLaboral, ana.ProduccionSobreCosto)
	}
	if ana.VariacionProduccionPct == nil || *ana.VariacionProduccionPct != 100 || ana.ServicioTop != "Masaje" || ana.ServicioTopCantidad != 2 {
		t.Fatalf("Ana: %+v", ana)
	}
	if ranking[1].CostoLaboral != nil {
		t.Fatal("quien no esta en RRHH no tiene costo laboral")
	}
	if res.ProduccionSobreCosto == nil || *res.ProduccionSobreCosto != 3 {
		t.Fatalf("produccion sobre costo del equipo = %v (solo de quienes tienen costo)", res.ProduccionSobreCosto)
	}
}

func TestPuntoDeEquilibrio(t *testing.T) {
	pe := puntoEquilibrio(finanzasRango{ventas: 10000, fijos: 4000, variables: 2000})
	// Margen de contribucion 80 %: equilibrio 5000, alcanzado 200 %, holgura 5000.
	if pe.MargenContribucionPct != 80 || *pe.IngresosEquilibrio != 5000 || *pe.AlcanzadoPct != 200 || *pe.Holgura != 5000 {
		t.Fatalf("punto de equilibrio = %+v", pe)
	}
	if sin := puntoEquilibrio(finanzasRango{}); sin.IngresosEquilibrio != nil {
		t.Fatal("sin ingresos no hay punto de equilibrio")
	}
}

func TestMesEnCursoProyectaElCierre(t *testing.T) {
	d := &pgsqlrepo.DatosReporte{Pagos: []pgsqlrepo.PagoReporteFila{
		{ID: 1, Dia: dia("2026-11-05"), Total: 1000}, {ID: 2, Dia: dia("2026-11-10"), Total: 500},
		{ID: 3, Dia: dia("2026-10-03"), Total: 800}, {ID: 4, Dia: dia("2026-10-20"), Total: 2200},
	}}
	m := mesEnCurso(d, dia("2026-11-10"))
	// 1500 en 10 dias: 150 por dia, 4500 en 30 dias. Octubre al dia 10: 800; completo: 3000.
	if m.Ingresos != 1500 || m.PromedioDiario != 150 || m.ProyeccionIngresos != 4500 || m.MesAnteriorAlCorte != 800 || m.MesAnteriorIngresos != 3000 {
		t.Fatalf("mes en curso = %+v", m)
	}
	if *m.VariacionAlCortePct != 87.5 || *m.ProyeccionVsMesAnteriorPct != 50 {
		t.Fatalf("variaciones = %v %v", *m.VariacionAlCortePct, *m.ProyeccionVsMesAnteriorPct)
	}
}

type datosFake struct {
	d            *pgsqlrepo.DatosReporte
	desde, hasta time.Time
	zona         string
}

func (f *datosFake) Cargar(_ context.Context, desde, hasta time.Time, zona string) (*pgsqlrepo.DatosReporte, error) {
	f.desde, f.hasta, f.zona = desde, hasta, zona
	return f.d, nil
}

func TestReporteDiarioCompleto(t *testing.T) {
	fake := &datosFake{d: datosDeEjemplo()}
	cfg := configPorDefecto()
	s := NewReportesPeriodicosService(fake, configFija{cfg})
	s.Ahora = func() time.Time { return time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC) } // 22:00 del 29 en La Paz
	llamadas := 0
	s.PonerAlDia = []func() (int, error){func() (int, error) { llamadas++; return 0, nil }}
	rep, err := s.GenerarReporte("diario", "")
	if err != nil {
		t.Fatal(err)
	}
	if llamadas != 1 || rep.Desde != "2026-11-29" || rep.Version != VersionReportePeriodico || fake.zona != "America/La_Paz" {
		t.Fatalf("desde=%s llamadas=%d zona=%s", rep.Desde, llamadas, fake.zona)
	}
	// El lapso leido cubre la tendencia (7 dias) y el mes anterior completo (para la proyeccion).
	if fake.desde.Format(fechaISO) != "2026-10-01" || fake.hasta.Format(fechaISO) != "2026-11-29" {
		t.Fatalf("lapso = %s..%s", fake.desde.Format(fechaISO), fake.hasta.Format(fechaISO))
	}
	ing, _ := indicadorPorClave(rep.Indicadores, "ingresos_total")
	if ing.Valor != 350 || ing.Comparaciones[0].Valor != 200 || *ing.Comparaciones[0].VariacionPct != 75 {
		t.Fatalf("ingresos = %+v", ing)
	}
	if len(rep.EstadoResultados) != 8 || rep.EstadoResultados[6].Clave != "utilidad_neta" || rep.EstadoResultados[6].Valor != 250 {
		t.Fatalf("estado de resultados = %+v", rep.EstadoResultados)
	}
	if rep.MesEnCurso == nil || rep.PuntoEquilibrio != nil {
		t.Fatal("el diario trae el mes en curso y no el punto de equilibrio")
	}
	if len(rep.Locales) != 2 || rep.Locales[0].Local != "SAN MARTIN" {
		t.Fatalf("locales = %+v", rep.Locales)
	}
	if len(rep.Personal.Locales) != 2 || len(rep.Servicios) != 3 || rep.Servicios[0].Servicio != "Masaje" {
		t.Fatalf("personal por local = %d, servicios = %+v", len(rep.Personal.Locales), rep.Servicios)
	}
	if rep.Clientes.PorCobrar != 300 || rep.Clientes.ClientesConDeuda != 2 {
		t.Fatalf("clientes = %+v", rep.Clientes)
	}
	nuevos, _ := indicadorPorClave(rep.Clientes.Indicadores, "clientes_nuevos")
	if nuevos.Valor != 1 {
		t.Fatalf("clientes nuevos = %v (solo el 11 empezo hoy)", nuevos.Valor)
	}
	// Hallazgos: las alertas van primero y hay conclusiones de dinero y de personal.
	if len(rep.Hallazgos) == 0 || rep.Hallazgos[0].Tipo != "alerta" {
		t.Fatalf("hallazgos = %+v", rep.Hallazgos)
	}
	textos := ""
	for _, h := range rep.Hallazgos {
		textos += h.Texto + "\n"
	}
	for _, esperado := range []string{"Los ingresos subieron 75,0 %", "Ana Rojas fue quien más atendió: 2 atenciones", "El servicio más realizado fue Masaje", "egresos pendientes",
		"El mayor egreso fue Alquiler", "Por cobrar a clientes hoy: Bs 300,00 (2 clientes)", "frente al día anterior"} {
		if !strings.Contains(textos, esperado) {
			t.Errorf("falta %q en:\n%s", esperado, textos)
		}
	}
	// No hay datos personales de clientes en el reporte.
	if strings.Contains(textos, "c10") {
		t.Fatal("el reporte no debe nombrar clientes")
	}
}

func TestReporteMensualTraePuntoDeEquilibrio(t *testing.T) {
	s := NewReportesPeriodicosService(&datosFake{d: datosDeEjemplo()}, configFija{configPorDefecto()})
	s.Ahora = func() time.Time { return time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC) }
	rep, err := s.GenerarReporte("mensual", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	if rep.PuntoEquilibrio == nil || rep.MesEnCurso != nil || len(rep.Tendencia.Filas) != 6 {
		t.Fatalf("mensual: pe=%v mes=%v tendencia=%d", rep.PuntoEquilibrio, rep.MesEnCurso, len(rep.Tendencia.Filas))
	}
	var _ models.ReportePeriodico = *rep
}
