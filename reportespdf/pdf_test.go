package reportespdf

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"atrevida-agenda-api/models"
)

func f(v float64) *float64 { return &v }

func ind(clave, nombre, unidad string, mejor bool, valor float64, anteriores ...float64) models.IndicadorPeriodo {
	i := models.IndicadorPeriodo{Clave: clave, Nombre: nombre, Unidad: unidad, MayorEsMejor: mejor, Valor: valor}
	for k, a := range anteriores {
		vc := models.ValorComparado{Clave: []string{"anterior", "semana_pasada"}[k], Valor: a, Diferencia: valor - a}
		if a != 0 && unidad != "porcentaje" {
			vc.VariacionPct = f((valor - a) / a * 100)
		}
		i.Comparaciones = append(i.Comparaciones, vc)
	}
	return i
}

func linea(nivel int, i models.IndicadorPeriodo, ingresos float64) models.LineaResultado {
	l := models.LineaResultado{IndicadorPeriodo: i, Nivel: nivel}
	if i.Unidad == "moneda" && ingresos > 0 {
		l.PctIngresos = f(i.Valor / ingresos * 100)
	}
	return l
}

// reporteDeEjemplo arma un reporte diario con muchas personas y servicios para forzar varias paginas.
func reporteDeEjemplo(personas int) *models.ReportePeriodico {
	rep := &models.ReportePeriodico{
		Version: 2, Tipo: "diario", Titulo: "Reporte diario del domingo 29 de noviembre de 2026",
		Desde: "2026-11-29", Hasta: "2026-11-29", GeneradoEn: "2026-11-29T22:00:05-04:00",
		ZonaHoraria: "America/La_Paz", Moneda: "Bs",
		Comparaciones: []models.PeriodoComparado{
			{Clave: "anterior", Etiqueta: "Día anterior (sáb 28/11)", Desde: "2026-11-28", Hasta: "2026-11-28"},
			{Clave: "semana_pasada", Etiqueta: "Mismo día de la semana pasada (dom 22/11)", Desde: "2026-11-22", Hasta: "2026-11-22"},
		},
		Hallazgos: []models.Hallazgo{
			{Tipo: "alerta", Texto: "Hay Bs 500,00 en egresos pendientes de pago en el periodo."},
			{Tipo: "positivo", Texto: "Los ingresos subieron 23,4 % frente a día anterior (sáb 28/11): Bs 1.850,50 contra Bs 1.500,00."},
			{Tipo: "negativo", Texto: "Insumos de cabina subió 45,0 % frente a día anterior (Bs 120,00 más)."},
			{Tipo: "info", Texto: "Al ritmo actual el mes cerraría con Bs 46.551,72 de ingresos (+10,8 % frente al mes anterior completo)."},
		},
		Indicadores: []models.IndicadorPeriodo{
			ind("ingresos_total", "Ingresos totales", "moneda", true, 1850.5, 1500, 2100),
			ind("egresos_total", "Egresos pagados", "moneda", false, 300, 450, 0),
			ind("utilidad_neta", "Utilidad neta", "moneda", true, 1550.5, 1050, 2100),
			ind("margen_pct", "Margen neto", "porcentaje", true, 83.8, 70, 100),
			ind("ticket_promedio", "Ticket promedio por cobro", "moneda", true, 102.8, 98, 110),
			ind("cobros", "Cobros realizados", "cantidad", true, 18, 15, 19),
			ind("atenciones", "Atenciones", "cantidad", true, 14, 12, 16),
			ind("atenciones_por_persona", "Atenciones por persona", "decimal", true, 2.3, 2.4, 2.7),
			ind("clientes_atendidos", "Clientes atendidos", "cantidad", true, 12, 11, 14),
			ind("clientes_nuevos", "Clientes nuevos", "cantidad", true, 3, 1, 2),
			ind("tasa_cancelacion_pct", "Tasa de cancelación", "porcentaje", false, 12.5, 8, 10),
		},
		Ingresos: models.MezclaIngresos{
			PorLinea: []models.Participacion{
				{Clave: "servicios", Nombre: "Servicios", Valor: 1200, ParticipacionPct: 66.7, Anterior: 1000, VariacionPct: f(20), Cantidad: 9},
				{Clave: "productos", Nombre: "Productos e insumos", Valor: 350.5, ParticipacionPct: 19.5, Anterior: 300, VariacionPct: f(16.8), Cantidad: 4},
				{Clave: "cobros_cuenta", Nombre: "Cobros a cuenta de clientes", Valor: 250, ParticipacionPct: 13.8, Anterior: 200, VariacionPct: f(25), Cantidad: 2},
			},
			PorMetodo: []models.Participacion{
				{Clave: "qr", Nombre: "QR", Valor: 900, ParticipacionPct: 50, Anterior: 800, VariacionPct: f(12.5), Cantidad: 9},
				{Clave: "efectivo", Nombre: "Efectivo", Valor: 900.5, ParticipacionPct: 50, Anterior: 700, VariacionPct: f(28.6), Cantidad: 9},
			},
		},
		Egresos: []models.CategoriaEgreso{
			{Categoria: "Insumos de cabina", Clase: "VARIABLE", Valor: 240, PctEgresos: 80, PctIngresos: f(13), Anterior: 120, VariacionPct: f(100)},
			{Categoria: "Limpieza", Clase: "VARIABLE", Valor: 60, PctEgresos: 20, PctIngresos: f(3.2), Anterior: 330, VariacionPct: f(-81.8)},
		},
		MesEnCurso: &models.MesEnCurso{Mes: "2026-11", Corte: "2026-11-29", DiasTranscurridos: 29, DiasDelMes: 30, Ingresos: 45000,
			Egresos: 30000, Utilidad: 15000, PromedioDiario: 1551.72, ProyeccionIngresos: 46551.72, MesAnteriorIngresos: 42000,
			MesAnteriorAlCorte: 40000, VariacionAlCortePct: f(12.5), ProyeccionVsMesAnteriorPct: f(10.8)},
		Tendencia: models.TendenciaPeriodo{Titulo: "Últimos 7 días"},
		Clientes: models.ClientesPeriodo{
			Indicadores: []models.IndicadorPeriodo{ind("clientes_atendidos", "Clientes atendidos", "cantidad", true, 12, 11, 14)},
			PorCobrar:   3120, ClientesConDeuda: 11, SaldoAFavor: 900,
		},
		Inventario: models.InventarioPeriodo{ValorStock: 15230.75, ItemsBajoStock: 3, CostoInsumos: 210, CostoInsumosPctIngresos: f(11.3)},
		Notas:      []string{"Los ajustes de saldo de clientes no son ingresos."},
	}
	ingresos := 1850.5
	rep.EstadoResultados = []models.LineaResultado{
		linea(0, ind("ingresos_ventas", "Ventas y cobros", "moneda", true, 1800.5, 1450, 2100), ingresos),
		linea(0, ind("ingresos_otros", "Otros ingresos", "moneda", true, 50, 50, 0), ingresos),
		linea(1, rep.Indicadores[0], ingresos),
		linea(0, ind("egresos_fijos", "Egresos fijos", "moneda", false, 0, 0, 0), ingresos),
		linea(0, ind("egresos_variables", "Egresos variables", "moneda", false, 300, 450, 0), ingresos),
		linea(1, rep.Indicadores[1], ingresos),
		linea(2, rep.Indicadores[2], ingresos),
		linea(2, rep.Indicadores[3], ingresos),
	}
	for i := 0; i < 7; i++ {
		m := 70.0 + float64(i)
		rep.Tendencia.Filas = append(rep.Tendencia.Filas, models.FilaTendencia{
			Etiqueta: fmt.Sprintf("día %d", 23+i), Ingresos: float64(900 + 150*i), Egresos: float64(200 + 40*(i%3)),
			Utilidad: float64(700 + 150*i - 40*(i%3)), MargenPct: &m, TicketPromedio: 100, Atenciones: 8 + i, EsActual: i == 6,
		})
	}
	total := 0.0
	for i := 0; i < personas; i++ {
		total += float64(1000 - 10*i)
	}
	for i := 0; i < personas; i++ {
		prod := float64(1000 - 10*i)
		p := models.PersonaPeriodo{
			Posicion: i + 1, Clave: fmt.Sprintf("e%d", i), Nombre: fmt.Sprintf("Persona número %d con nombre largo", i+1),
			Atenciones: 10 - i%5, AtencionesAnterior: 8, VariacionAtencionesPct: f(25), DiasTrabajados: 1, AtencionesPorDia: 10,
			Produccion: prod, ProduccionAnterior: 900, VariacionProduccionPct: f((prod - 900) / 9), ParticipacionPct: prod / total * 100,
			ProduccionPorAtencion: 100, ServicioTop: "Masaje", ServicioTopCantidad: 6,
			Servicios: []models.ServicioPersona{{Servicio: "Masaje", Atenciones: 6, ParticipacionPct: 60}, {Servicio: "Facial con nombre largo de catálogo", Atenciones: 4, ParticipacionPct: 40}},
		}
		if i%3 != 2 {
			p.CostoLaboral = f(300)
			p.ProduccionSobreCosto = f(prod / 300)
		}
		rep.Personal.Ranking = append(rep.Personal.Ranking, p)
		rep.Servicios = append(rep.Servicios, models.ServicioPeriodo{
			Servicio: fmt.Sprintf("Servicio %d", i+1), Atenciones: 5, AtencionesAnterior: 4, VariacionPct: f(25), Produccion: prod,
			ParticipacionPct: prod / total * 100, Personas: 2, TopNombre: "María",
		})
	}
	rep.Personal.Resumen = models.ResumenPersonal{Atenciones: 14, AtencionesAnterior: 12, VariacionAtencionesPct: f(16.7), Personas: personas,
		Produccion: total, ProduccionAnterior: total * 0.9, VariacionProduccionPct: f(11.1), ProduccionPorAtencion: 171.4,
		AtencionesPorPersona: 2.3, CostoLaboral: 1800, ProduccionSobreCosto: f(2.4), MinutosAtendidos: 840}
	rep.Locales = []models.LocalPeriodo{
		{Local: "SAN MARTIN", ParticipacionIngresosPct: 60, Indicadores: []models.IndicadorPeriodo{
			ind("ingresos_total", "Ingresos totales", "moneda", true, 1110, 900, 1200), ind("egresos_total", "Egresos pagados", "moneda", false, 200, 300, 0),
			ind("utilidad_neta", "Utilidad neta", "moneda", true, 910, 600, 1200), ind("margen_pct", "Margen neto", "porcentaje", true, 82, 66.7, 100),
			ind("ticket_promedio", "Ticket", "moneda", true, 100, 90, 120),
			ind("atenciones", "Atenciones", "cantidad", true, 9, 7, 10), ind("clientes_atendidos", "Clientes", "cantidad", true, 8, 7, 9)}},
		{Local: "PASEO ARANJUEZ", ParticipacionIngresosPct: 40, Indicadores: []models.IndicadorPeriodo{
			ind("ingresos_total", "Ingresos totales", "moneda", true, 740.5, 600, 900), ind("egresos_total", "Egresos pagados", "moneda", false, 900, 150, 0),
			ind("utilidad_neta", "Utilidad neta", "moneda", true, -159.5, 450, 900), ind("margen_pct", "Margen neto", "porcentaje", true, -21.5, 75, 100),
			ind("ticket_promedio", "Ticket", "moneda", true, 105, 100, 110),
			ind("atenciones", "Atenciones", "cantidad", true, 5, 5, 6), ind("clientes_atendidos", "Clientes", "cantidad", true, 4, 4, 5)}},
	}
	return rep
}

func TestGenerarPDFConListasLargasNoOmiteFilas(t *testing.T) {
	rep := reporteDeEjemplo(60)
	pdf, err := Generar(rep)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("no es un PDF: %q", pdf[:8])
	}
	// 60 personas y 60 servicios no caben en una pagina: el PDF sigue en varias, sin omitir filas.
	if paginas := bytes.Count(pdf, []byte("/Type /Page\n")); paginas < 5 {
		t.Fatalf("paginas = %d, esperaba varias", paginas)
	}
	if salida := os.Getenv("REPORTE_PDF_SALIDA"); salida != "" {
		if err := os.WriteFile(salida, pdf, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGenerarPDFMensualConPuntoDeEquilibrioYSinDatos(t *testing.T) {
	rep := &models.ReportePeriodico{Tipo: "mensual", Titulo: "Reporte mensual de noviembre 2026", Desde: "2026-11-01", Hasta: "2026-11-30",
		PuntoEquilibrio: &models.PuntoEquilibrio{EgresosFijos: 4000, MargenContribucionPct: 80, IngresosEquilibrio: f(5000), AlcanzadoPct: f(80), Holgura: f(-1000)}}
	pdf, err := Generar(rep)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("un reporte casi vacío también debe generarse: err=%v", err)
	}
}

func TestCorreoIncluyeIndicadoresYHallazgos(t *testing.T) {
	texto := ResumenTexto(reporteDeEjemplo(3), "r.pdf", "r.json", "Se envía a las 22:00.")
	for _, esperado := range []string{"- Ingresos totales: Bs 1.850,50 (+23,4 %)", "- Margen neto: 83,8 % (+13,8 pts)",
		"- ATENCIÓN: Hay Bs 500,00 en egresos pendientes", "Lo más importante:", "r.json"} {
		if !strings.Contains(texto, esperado) {
			t.Errorf("falta %q en:\n%s", esperado, texto)
		}
	}
}

func TestFormatos(t *testing.T) {
	casos := map[string]string{
		numero(1234.5):                           "1.234,50",
		numero(-0.5):                             "-0,50",
		cantidad(1234567):                        "1.234.567",
		variacion(f(12.345)):                     "+12,3 %",
		variacion(f(-3)):                         "-3,0 %",
		variacion(nil):                           "—",
		diferenciaPuntos(2):                      "+2,0 pts",
		mesTexto("2026-11"):                      "noviembre 2026",
		fechaCorta("2026-11-29"):                 "29/11/2026",
		periodoTexto("2026-11-23", "2026-11-29"): "del 23/11/2026 al 29/11/2026",
	}
	for got, want := range casos {
		if got != want {
			t.Errorf("got %q, quiero %q", got, want)
		}
	}
}

func TestCorreoResumeAtencionesSinProduccion(t *testing.T) {
	texto := ResumenTexto(reporteDeEjemplo(3), "r.pdf", "r.json", "")
	if !strings.Contains(texto, "- Atenciones: 14 (+16,7 %)") || !strings.Contains(texto, "- Atenciones por persona: 2,3") {
		t.Errorf("faltan las atenciones en:\n%s", texto)
	}
	if strings.Contains(texto, "Producción") {
		t.Errorf("el correo ya no debe hablar de producción:\n%s", texto)
	}
}
