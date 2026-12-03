// Package reportespdf dibuja el reporte gerencial (diario, semanal o mensual) en PDF, como un tablero de BI:
// indicadores clave con su variacion, hallazgos, estado de resultados, mezcla de ingresos, egresos, proyeccion,
// rendimiento del personal, servicios y locales. Usa las fuentes estandar del PDF con codificacion Windows-1252, que
// cubre el espanol, asi no hay archivos de fuente que incluir y el texto se puede copiar y leer con una IA.
package reportespdf

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"time"

	"atrevida-agenda-api/models"

	"github.com/go-pdf/fpdf"
)

type rgb struct{ r, g, b int }

var (
	colAcento     = rgb{236, 0, 140}
	colSecundario = rgb{146, 39, 143}
	colTexto      = rgb{34, 34, 38}
	colTenue      = rgb{110, 110, 118}
	colFondoCab   = rgb{250, 232, 243}
	colTarjeta    = rgb{251, 247, 250}
	colRaya       = rgb{248, 248, 250}
	colBorde      = rgb{226, 226, 232}
	colBueno      = rgb{22, 128, 74}
	colMalo       = rgb{196, 36, 60}
	colAlerta     = rgb{214, 110, 20}
	colEgreso     = rgb{120, 120, 134}
	colBarra      = rgb{246, 200, 228}
	colBlanco     = rgb{255, 255, 255}
)

const (
	margen      = 12.0
	anchoPagina = 210.0
	altoPagina  = 297.0
	margenAbajo = 16.0
	util        = anchoPagina - 2*margen
	altoFila    = 6.0
)

type doc struct {
	pdf    *fpdf.Fpdf
	tr     func(string) string
	rep    *models.ReportePeriodico
	moneda string
}

// col es una columna de tabla: titulo, ancho en mm y alineacion (L, C o R).
type col struct {
	titulo string
	ancho  float64
	alin   string
}

// celda es el contenido de una celda. barra (0 a 1) dibuja una barra de fondo proporcional.
type celda struct {
	texto   string
	color   *rgb
	negrita bool
	barra   float64
}

func c(texto string) celda { return celda{texto: texto} }

// Generar dibuja el reporte y devuelve los bytes del PDF.
func Generar(rep *models.ReportePeriodico) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	d := &doc{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor(""), rep: rep, moneda: rep.Moneda}
	if d.moneda == "" {
		d.moneda = "Bs"
	}
	pdf.SetTitle(rep.Titulo, true)
	pdf.SetAuthor("AtrevidaFit", true)
	pdf.SetSubject("Reporte "+rep.Tipo+" "+rep.Desde+" "+rep.Hasta, true)
	pdf.SetCreator("Atrevida Fit - Agenda API", true)
	pdf.SetMargins(margen, 18, margen)
	pdf.SetAutoPageBreak(true, margenAbajo)
	pdf.AliasNbPages("{nb}")
	pdf.SetHeaderFunc(d.cabecera)
	pdf.SetFooterFunc(d.pie)
	pdf.AddPage()

	d.portada()
	d.finanzas()
	d.ingresos()
	d.egresos()
	d.personal()
	d.servicios()
	d.locales()
	d.clientes()
	d.notas()

	if err := pdf.Error(); err != nil {
		return nil, fmt.Errorf("no se pudo dibujar el PDF: %w", err)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("no se pudo generar el PDF: %w", err)
	}
	return buf.Bytes(), nil
}

// ── Utilidades de dibujo ──────────────────────────────────────────────────────

func (d *doc) color(c rgb)                       { d.pdf.SetTextColor(c.r, c.g, c.b) }
func (d *doc) relleno(c rgb)                     { d.pdf.SetFillColor(c.r, c.g, c.b) }
func (d *doc) trazo(c rgb)                       { d.pdf.SetDrawColor(c.r, c.g, c.b) }
func (d *doc) fuente(estilo string, tam float64) { d.pdf.SetFont("Helvetica", estilo, tam) }

func (d *doc) queda() float64 { return altoPagina - margenAbajo - d.pdf.GetY() }

func (d *doc) asegurar(mm float64) {
	if d.queda() < mm {
		d.pdf.AddPage()
	}
}

// ajustar recorta el texto para que entre en el ancho dado, con puntos suspensivos.
func (d *doc) ajustar(s string, ancho float64) string {
	t := d.tr(s)
	maximo := ancho - 2
	if d.pdf.GetStringWidth(t) <= maximo {
		return t
	}
	puntos := d.tr("…")
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		t = d.tr(strings.TrimSpace(string(r))) + puntos
		if d.pdf.GetStringWidth(t) <= maximo {
			return t
		}
	}
	return puntos
}

func (d *doc) cabecera() {
	d.trazo(colAcento)
	d.pdf.SetLineWidth(0.8)
	d.pdf.Line(margen, 10, anchoPagina-margen, 10)
	d.pdf.SetXY(margen, 11.5)
	d.fuente("B", 8)
	d.color(colAcento)
	d.pdf.CellFormat(util/2, 4, d.tr("AtrevidaFit · Reporte gerencial "+d.rep.Tipo), "", 0, "L", false, 0, "")
	d.fuente("", 8)
	d.color(colTenue)
	d.pdf.CellFormat(util/2, 4, d.tr(periodoTexto(d.rep.Desde, d.rep.Hasta)), "", 1, "R", false, 0, "")
	d.pdf.SetY(18)
}

func (d *doc) pie() {
	d.pdf.SetY(-11)
	d.fuente("", 7)
	d.color(colTenue)
	generado := d.rep.GeneradoEn
	if t, err := time.Parse(time.RFC3339, d.rep.GeneradoEn); err == nil {
		generado = t.Format("02/01/2006 15:04")
	}
	d.pdf.CellFormat(util/2, 4, d.tr("Generado el "+generado+" ("+d.rep.ZonaHoraria+")"), "", 0, "L", false, 0, "")
	d.pdf.CellFormat(util/2, 4, d.tr(fmt.Sprintf("Página %d de {nb}", d.pdf.PageNo())), "", 0, "R", false, 0, "")
}

// seccion abre una seccion nueva con su titulo y una bajada opcional.
func (d *doc) seccion(titulo, bajada string) {
	d.asegurar(40)
	d.pdf.Ln(3)
	y := d.pdf.GetY()
	d.relleno(colAcento)
	d.pdf.Rect(margen, y+0.8, 1.6, 6, "F")
	d.pdf.SetX(margen + 4)
	d.fuente("B", 13)
	d.color(colTexto)
	d.pdf.CellFormat(util-4, 8, d.tr(titulo), "", 1, "L", false, 0, "")
	if bajada != "" {
		d.fuente("", 8)
		d.color(colTenue)
		d.pdf.MultiCell(util, 4, d.tr(bajada), "", "L", false)
	}
	d.pdf.Ln(1.5)
}

func (d *doc) subtitulo(s string) {
	d.asegurar(24)
	d.pdf.Ln(2)
	d.fuente("B", 10)
	d.color(colSecundario)
	d.pdf.CellFormat(util, 6, d.tr(s), "", 1, "L", false, 0, "")
}

func (d *doc) vacio(s string) {
	d.fuente("I", 8.5)
	d.color(colTenue)
	d.pdf.CellFormat(util, 6, d.tr(s), "", 1, "L", false, 0, "")
}

func (d *doc) encabezadoTabla(cols []col) {
	d.fuente("B", 7.2)
	d.color(colTexto)
	d.relleno(colFondoCab)
	d.trazo(colBorde)
	d.pdf.SetLineWidth(0.2)
	for _, cl := range cols {
		d.pdf.CellFormat(cl.ancho, altoFila, d.ajustar(cl.titulo, cl.ancho), "B", 0, cl.alin, true, 0, "")
	}
	d.pdf.Ln(-1)
}

// tabla dibuja una tabla completa; si no entra, sigue en la pagina siguiente repitiendo el encabezado. Ninguna fila
// se omite. estilo dice, por fila, si va resaltada (fondo) o en negrita.
func (d *doc) tabla(cols []col, filas [][]celda, estilo func(i int) (resaltar, negrita bool)) {
	d.asegurar(altoFila * 3)
	d.encabezadoTabla(cols)
	for i, fila := range filas {
		if d.queda() < altoFila {
			d.pdf.AddPage()
			d.encabezadoTabla(cols)
		}
		resaltar, negrita := false, false
		if estilo != nil {
			resaltar, negrita = estilo(i)
		}
		y := d.pdf.GetY()
		x := margen
		if resaltar {
			d.relleno(colFondoCab)
			d.pdf.Rect(margen, y, util, altoFila, "F")
		} else if i%2 == 1 {
			d.relleno(colRaya)
			d.pdf.Rect(margen, y, util, altoFila, "F")
		}
		for j, cl := range cols {
			cd := celda{}
			if j < len(fila) {
				cd = fila[j]
			}
			if cd.barra > 0 {
				d.relleno(colBarra)
				d.pdf.Rect(x+0.6, y+1, (cl.ancho-1.2)*math.Min(cd.barra, 1), altoFila-2, "F")
			}
			e := ""
			if cd.negrita || negrita {
				e = "B"
			}
			d.fuente(e, 7.4)
			if cd.color != nil {
				d.color(*cd.color)
			} else {
				d.color(colTexto)
			}
			d.pdf.SetXY(x, y)
			d.pdf.CellFormat(cl.ancho, altoFila, d.ajustar(cd.texto, cl.ancho), "", 0, cl.alin, false, 0, "")
			x += cl.ancho
		}
		d.pdf.SetXY(margen, y+altoFila)
	}
	d.trazo(colBorde)
	d.pdf.Line(margen, d.pdf.GetY(), anchoPagina-margen, d.pdf.GetY())
	d.pdf.Ln(2)
}

// pares dibuja "dato: valor" en dos columnas.
func (d *doc) pares(datos [][2]string) {
	ancho := util / 2
	for i := 0; i < len(datos); i += 2 {
		d.asegurar(6)
		for j := i; j < i+2 && j < len(datos); j++ {
			d.fuente("", 8.3)
			d.color(colTenue)
			d.pdf.CellFormat(ancho*0.56, 5.4, d.ajustar(datos[j][0], ancho*0.56), "", 0, "L", false, 0, "")
			d.fuente("B", 8.3)
			d.color(colTexto)
			d.pdf.CellFormat(ancho*0.44, 5.4, d.ajustar(datos[j][1], ancho*0.44), "", 0, "L", false, 0, "")
		}
		d.pdf.Ln(-1)
	}
	d.pdf.Ln(1)
}

// colorCambio: verde si el cambio es bueno, rojo si es malo; nil si no hay cambio.
func colorCambio(diferencia float64, mayorEsMejor bool) *rgb {
	if math.Abs(diferencia) < 0.005 {
		return nil
	}
	if (diferencia > 0) == mayorEsMejor {
		return &colBueno
	}
	return &colMalo
}

func colorPtr(v *float64, mayorEsMejor bool) *rgb {
	if v == nil {
		return nil
	}
	return colorCambio(*v, mayorEsMejor)
}

// flecha dibuja un triangulo hacia arriba o abajo de alto h con la punta en (x, y) o la base en y.
func (d *doc) flecha(x, y, h float64, arriba bool, c rgb) {
	d.relleno(c)
	if arriba {
		d.pdf.Polygon([]fpdf.PointType{{X: x, Y: y + h}, {X: x + h, Y: y + h}, {X: x + h/2, Y: y}}, "F")
	} else {
		d.pdf.Polygon([]fpdf.PointType{{X: x, Y: y}, {X: x + h, Y: y}, {X: x + h/2, Y: y + h}}, "F")
	}
}

// etiquetaCorta nombra una comparacion en encabezados de tabla.
func (d *doc) etiquetaCorta(clave string) string {
	switch clave {
	case "semana_pasada":
		return "Sem. pasada"
	case "anio_pasado":
		return "Año pasado"
	}
	switch d.rep.Tipo {
	case "diario":
		return "Día anterior"
	case "semanal":
		return "Sem. anterior"
	default:
		return "Mes anterior"
	}
}

func (d *doc) principal() string {
	if len(d.rep.Comparaciones) == 0 {
		return ""
	}
	return strings.ToLower(d.etiquetaCorta(d.rep.Comparaciones[0].Clave))
}

func textoVariacion(ind models.IndicadorPeriodo, vc models.ValorComparado) string {
	if ind.Unidad == "porcentaje" {
		return diferenciaPuntos(vc.Diferencia)
	}
	return variacion(vc.VariacionPct)
}

// ── Portada: tablero ejecutivo ──────────────────────────────────────────────────

func (d *doc) portada() {
	// Banda del titulo.
	y := d.pdf.GetY()
	d.relleno(colAcento)
	d.pdf.Rect(margen, y, util, 20, "F")
	d.relleno(colSecundario)
	d.pdf.Rect(margen+util*0.72, y, util*0.28, 20, "F")
	d.pdf.SetXY(margen+5, y+3)
	d.fuente("B", 15)
	d.color(colBlanco)
	d.pdf.CellFormat(util-10, 7, d.ajustar(d.rep.Titulo, util-10), "", 1, "L", false, 0, "")
	d.pdf.SetX(margen + 5)
	d.fuente("", 8.5)
	d.pdf.CellFormat(util-10, 5, d.tr("Periodo: "+periodoTexto(d.rep.Desde, d.rep.Hasta)+"  ·  Montos en "+d.moneda), "", 1, "L", false, 0, "")
	d.pdf.SetY(y + 22)
	for _, cmp := range d.rep.Comparaciones {
		d.fuente("", 8)
		d.color(colTenue)
		d.pdf.CellFormat(util, 4.2, d.tr("Comparado con "+cmp.Etiqueta+" — "+periodoTexto(cmp.Desde, cmp.Hasta)), "", 1, "L", false, 0, "")
	}
	d.pdf.Ln(2)
	d.tarjetas(d.rep.Indicadores)
	d.hallazgos()
}

// tarjetas dibuja los indicadores clave en tarjetas de cuatro por fila.
func (d *doc) tarjetas(inds []models.IndicadorPeriodo) {
	const porFila, alto, sep = 4, 21.0, 2.5
	ancho := (util - sep*(porFila-1)) / porFila
	var y float64
	for i, ind := range inds {
		if i%porFila == 0 {
			d.asegurar(alto + sep)
			y = d.pdf.GetY()
		}
		x := margen + float64(i%porFila)*(ancho+sep)
		d.relleno(colTarjeta)
		d.trazo(colBorde)
		d.pdf.SetLineWidth(0.2)
		d.pdf.RoundedRect(x, y, ancho, alto, 1.8, "1234", "FD")
		d.pdf.SetXY(x+3, y+2.2)
		d.fuente("", 7.2)
		d.color(colTenue)
		d.pdf.CellFormat(ancho-6, 3.8, d.ajustar(ind.Nombre, ancho-6), "", 0, "L", false, 0, "")
		d.pdf.SetXY(x+3, y+6.6)
		d.fuente("B", 12.5)
		d.color(colTexto)
		d.pdf.CellFormat(ancho-6, 6.5, d.ajustar(valorUnidad(d.moneda, ind.Unidad, ind.Valor), ancho-6), "", 0, "L", false, 0, "")
		if len(ind.Comparaciones) > 0 {
			vc := ind.Comparaciones[0]
			col := colorCambio(vc.Diferencia, ind.MayorEsMejor)
			texto := textoVariacion(ind, vc) + " vs " + d.principal()
			if ind.Unidad != "porcentaje" && vc.VariacionPct == nil {
				// Sin base para comparar (el periodo anterior fue 0): no hay flecha ni porcentaje.
				col, texto = nil, "sin datos en "+d.principal()
			}
			tx := x + 3
			if col != nil && math.Abs(vc.Diferencia) >= 0.005 {
				d.flecha(x+3, y+15.1, 2.4, vc.Diferencia > 0, *col)
				tx += 3.4
			}
			d.pdf.SetXY(tx, y+14.4)
			d.fuente("B", 7)
			if col != nil {
				d.color(*col)
			} else {
				d.color(colTenue)
			}
			d.pdf.CellFormat(ancho-(tx-x)-2, 3.8, d.ajustar(texto, ancho-(tx-x)-2), "", 0, "L", false, 0, "")
		}
		if i%porFila == porFila-1 || i == len(inds)-1 {
			d.pdf.SetXY(margen, y+alto+sep)
		}
	}
}

func (d *doc) hallazgos() {
	d.subtitulo("Lo más importante del periodo")
	if len(d.rep.Hallazgos) == 0 {
		d.vacio("Sin movimientos para destacar.")
		return
	}
	for _, h := range d.rep.Hallazgos {
		d.asegurar(9)
		col := colSecundario
		switch h.Tipo {
		case "positivo":
			col = colBueno
		case "negativo":
			col = colMalo
		case "alerta":
			col = colAlerta
		}
		y := d.pdf.GetY()
		d.relleno(col)
		d.pdf.Circle(margen+1.6, y+2.5, 1.1, "F")
		d.pdf.SetXY(margen+5, y)
		d.fuente("", 8.6)
		d.color(colTexto)
		if h.Tipo == "alerta" {
			d.fuente("B", 8.6)
		}
		d.pdf.MultiCell(util-5, 4.8, d.tr(h.Texto), "", "L", false)
		d.pdf.Ln(0.6)
	}
}

// ── Finanzas ────────────────────────────────────────────────────────────────────

func (d *doc) columnasComparadas(primera string, anchoPrimera, anchoActual float64, conPct bool) ([]col, float64) {
	n := len(d.rep.Comparaciones)
	cols := []col{{primera, anchoPrimera, "L"}, {"Actual", anchoActual, "R"}}
	resto := util - anchoPrimera - anchoActual
	if conPct {
		cols = append(cols, col{"% ingresos", 17, "R"})
		resto -= 17
	}
	ancho := resto / float64(2*maxInt(n, 1))
	for _, cmp := range d.rep.Comparaciones {
		cols = append(cols, col{d.etiquetaCorta(cmp.Clave), ancho, "R"}, col{"Variación", ancho, "R"})
	}
	return cols, ancho
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (d *doc) finanzas() {
	d.seccion("Resultados financieros", "Estado de resultados del periodo: lo cobrado y los otros ingresos, menos los egresos pagados.")
	cols, _ := d.columnasComparadas("Concepto", 46, 27, true)
	filas := [][]celda{}
	for _, l := range d.rep.EstadoResultados {
		pct := ""
		if l.PctIngresos != nil && l.Unidad == "moneda" {
			pct = porcentaje(*l.PctIngresos)
		}
		nombre := l.Nombre
		if l.Nivel == 0 {
			nombre = "   " + nombre
		}
		fila := []celda{c(nombre), {texto: valorUnidad(d.moneda, l.Unidad, l.Valor), negrita: true}, c(pct)}
		for _, vc := range l.Comparaciones {
			fila = append(fila, c(valorUnidad(d.moneda, l.Unidad, vc.Valor)),
				celda{texto: textoVariacion(l.IndicadorPeriodo, vc), color: colorCambio(vc.Diferencia, l.MayorEsMejor)})
		}
		filas = append(filas, fila)
	}
	d.tabla(cols, filas, func(i int) (bool, bool) {
		n := d.rep.EstadoResultados[i].Nivel
		return n == 2, n >= 1
	})

	if m := d.rep.MesEnCurso; m != nil {
		d.subtitulo(fmt.Sprintf("Mes en curso (%s): acumulado y proyección", mesTexto(m.Mes)))
		d.pares([][2]string{
			{"Cobrado del 1 al " + fechaCorta(m.Corte)[:5], dinero(d.moneda, m.Ingresos)},
			{"Egresos pagados en el mes", dinero(d.moneda, m.Egresos)},
			{"Utilidad del mes hasta hoy", dinero(d.moneda, m.Utilidad)},
			{"Promedio cobrado por día", dinero(d.moneda, m.PromedioDiario)},
			{"Mes anterior al mismo día", dinero(d.moneda, m.MesAnteriorAlCorte) + "  (" + variacion(m.VariacionAlCortePct) + ")"},
			{"Mes anterior completo", dinero(d.moneda, m.MesAnteriorIngresos)},
			{"Proyección de cierre del mes", dinero(d.moneda, m.ProyeccionIngresos) + "  (" + variacion(m.ProyeccionVsMesAnteriorPct) + ")"},
			{"Días transcurridos", fmt.Sprintf("%d de %d", m.DiasTranscurridos, m.DiasDelMes)},
		})
		d.barraProgreso("Avance del mes contra el mes anterior completo", m.Ingresos, m.MesAnteriorIngresos)
	}
	if pe := d.rep.PuntoEquilibrio; pe != nil {
		d.subtitulo("Punto de equilibrio del mes")
		eq, alc, hol := "—", "—", "—"
		if pe.IngresosEquilibrio != nil {
			eq = dinero(d.moneda, *pe.IngresosEquilibrio)
		}
		if pe.AlcanzadoPct != nil {
			alc = porcentaje(*pe.AlcanzadoPct)
		}
		if pe.Holgura != nil {
			hol = dinero(d.moneda, *pe.Holgura)
		}
		d.pares([][2]string{
			{"Egresos fijos pagados", dinero(d.moneda, pe.EgresosFijos)},
			{"Egresos variables pagados", dinero(d.moneda, pe.EgresosVariables)},
			{"Margen de contribución", porcentaje(pe.MargenContribucionPct)},
			{"Ingresos de equilibrio", eq},
			{"Equilibrio alcanzado", alc},
			{"Por encima (o debajo) del equilibrio", hol},
		})
		if pe.IngresosEquilibrio != nil && *pe.IngresosEquilibrio > 0 {
			ingresos := 0.0
			for _, l := range d.rep.EstadoResultados {
				if l.Clave == "ingresos_total" {
					ingresos = l.Valor
				}
			}
			d.barraProgreso("Ingresos del mes contra el punto de equilibrio", ingresos, *pe.IngresosEquilibrio)
		}
	}
	d.tendencia()
}

func mesTexto(yyyymm string) string {
	meses := []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}
	var y, m int
	if _, err := fmt.Sscanf(yyyymm, "%d-%d", &y, &m); err != nil || m < 1 || m > 12 {
		return yyyymm
	}
	return fmt.Sprintf("%s %d", meses[m-1], y)
}

// barraProgreso dibuja una barra con el avance de valor sobre meta (puede pasar del 100 %).
func (d *doc) barraProgreso(titulo string, valor, meta float64) {
	if meta <= 0 {
		return
	}
	d.asegurar(12)
	pct := valor / meta
	d.fuente("", 7.5)
	d.color(colTenue)
	d.pdf.CellFormat(util, 4, d.tr(fmt.Sprintf("%s: %s", titulo, porcentaje(pct*100))), "", 1, "L", false, 0, "")
	y := d.pdf.GetY() + 0.5
	d.relleno(colRaya)
	d.trazo(colBorde)
	d.pdf.Rect(margen, y, util, 4, "FD")
	col := colAcento
	if pct >= 1 {
		col = colBueno
	}
	d.relleno(col)
	d.pdf.Rect(margen, y, util*math.Min(pct, 1), 4, "F")
	d.pdf.SetY(y + 6.5)
}

func (d *doc) tendencia() {
	t := d.rep.Tendencia
	d.subtitulo("Tendencia: " + t.Titulo)
	if len(t.Filas) == 0 {
		d.vacio("Sin datos.")
		return
	}
	d.grafico(t.Filas)
	cols := []col{
		{"Periodo", 38, "L"}, {"Ingresos", 28, "R"}, {"Egresos", 26, "R"}, {"Utilidad", 26, "R"},
		{"Margen", 18, "R"}, {"Ticket prom.", 26, "R"}, {"Atenciones", 24, "R"},
	}
	filas := make([][]celda, 0, len(t.Filas))
	for _, f := range t.Filas {
		ut := celda{texto: dinero(d.moneda, f.Utilidad)}
		if f.Utilidad < 0 {
			ut.color = &colMalo
		}
		mg := "—"
		if f.MargenPct != nil {
			mg = porcentaje(*f.MargenPct)
		}
		filas = append(filas, []celda{
			c(f.Etiqueta), c(dinero(d.moneda, f.Ingresos)), c(dinero(d.moneda, f.Egresos)), ut, c(mg),
			c(dinero(d.moneda, f.TicketPromedio)), c(cantidad(float64(f.Atenciones))),
		})
	}
	d.tabla(cols, filas, func(i int) (bool, bool) { return t.Filas[i].EsActual, t.Filas[i].EsActual })
}

// grafico dibuja barras de ingresos y egresos y una linea de utilidad por fila de la tendencia.
func (d *doc) grafico(filas []models.FilaTendencia) {
	maximo := 0.0
	for _, f := range filas {
		maximo = math.Max(maximo, math.Max(f.Ingresos, f.Egresos))
	}
	if maximo <= 0 {
		d.vacio("Sin ingresos ni egresos en estos periodos.")
		return
	}
	alto := 46.0
	d.asegurar(alto + 14)
	x0, y0 := margen+2, d.pdf.GetY()+4
	base := y0 + alto
	d.fuente("", 7)
	leyenda := []struct {
		nombre string
		col    rgb
	}{{"Ingresos", colAcento}, {"Egresos", colEgreso}, {"Utilidad", colSecundario}}
	lx := x0
	for _, l := range leyenda {
		d.relleno(l.col)
		d.pdf.Rect(lx, y0-3.5, 3, 2.5, "F")
		d.color(colTexto)
		d.pdf.Text(lx+4, y0-1.4, d.tr(l.nombre))
		lx += 22
	}
	d.trazo(colBorde)
	d.pdf.SetLineWidth(0.2)
	d.pdf.Line(x0, base, x0+util-4, base)
	grupo := (util - 4) / float64(len(filas))
	barra := math.Min(grupo*0.3, 11)
	escala := (alto - 6) / maximo
	var prev *fpdf.PointType
	for i, f := range filas {
		gx := x0 + float64(i)*grupo + (grupo-2*barra-1)/2
		for j, v := range []float64{f.Ingresos, f.Egresos} {
			h := math.Max(v*escala, 0)
			if j == 0 {
				d.relleno(colAcento)
			} else {
				d.relleno(colEgreso)
			}
			d.pdf.Rect(gx+float64(j)*(barra+1), base-h, barra, h, "F")
		}
		// Utilidad: punto y linea (si es negativa queda en la base, marcada en rojo).
		px := x0 + float64(i)*grupo + grupo/2
		py := base - math.Max(f.Utilidad*escala, 0)
		punto := fpdf.PointType{X: px, Y: py}
		d.trazo(colSecundario)
		d.pdf.SetLineWidth(0.5)
		if prev != nil {
			d.pdf.Line(prev.X, prev.Y, punto.X, punto.Y)
		}
		if f.Utilidad < 0 {
			d.relleno(colMalo)
		} else {
			d.relleno(colSecundario)
		}
		d.pdf.Circle(px, py, 0.9, "F")
		prev = &punto
		estilo := ""
		if f.EsActual {
			estilo = "B"
		}
		d.fuente(estilo, 6.5)
		d.color(colTexto)
		d.pdf.SetXY(x0+float64(i)*grupo, base+1)
		d.pdf.CellFormat(grupo, 3.5, d.ajustar(f.Etiqueta, grupo), "", 0, "C", false, 0, "")
	}
	d.pdf.SetLineWidth(0.2)
	d.pdf.SetY(base + 7)
}

// ── Ingresos y egresos ──────────────────────────────────────────────────────────

func (d *doc) tablaParticipacion(primera string, partes []models.Participacion, cantidadTitulo string) {
	if len(partes) == 0 {
		d.vacio("Sin cobros en el periodo.")
		return
	}
	cols := []col{
		{primera, 56, "L"}, {cantidadTitulo, 18, "R"}, {"Monto", 30, "R"}, {"Participación", 32, "L"},
		{"Antes", 26, "R"}, {"Variación", 24, "R"},
	}
	filas := [][]celda{}
	for _, p := range partes {
		filas = append(filas, []celda{
			c(p.Nombre), c(cantidad(float64(p.Cantidad))), {texto: dinero(d.moneda, p.Valor), negrita: true},
			{texto: porcentaje(p.ParticipacionPct), barra: p.ParticipacionPct / 100},
			c(dinero(d.moneda, p.Anterior)), {texto: variacion(p.VariacionPct), color: colorPtr(p.VariacionPct, true)},
		})
	}
	d.tabla(cols, filas, nil)
}

func (d *doc) ingresos() {
	d.seccion("De dónde vienen los ingresos", "Lo cobrado por línea de negocio y por método de pago, comparado con "+d.principal()+".")
	d.subtitulo("Por línea de negocio")
	d.tablaParticipacion("Línea", d.rep.Ingresos.PorLinea, "Cant.")
	d.subtitulo("Por método de pago")
	d.tablaParticipacion("Método", d.rep.Ingresos.PorMetodo, "Cobros")
}

func (d *doc) egresos() {
	d.seccion("Egresos por categoría", "Egresos pagados, su peso sobre los egresos y sobre los ingresos, comparados con "+d.principal()+".")
	if len(d.rep.Egresos) == 0 {
		d.vacio("Sin egresos pagados en el periodo.")
		return
	}
	cols := []col{
		{"Categoría", 50, "L"}, {"Clase", 17, "L"}, {"Monto", 27, "R"}, {"% egresos", 26, "L"},
		{"% ingresos", 18, "R"}, {"Antes", 26, "R"}, {"Variación", 22, "R"},
	}
	filas := [][]celda{}
	for _, e := range d.rep.Egresos {
		pi := "—"
		if e.PctIngresos != nil {
			pi = porcentaje(*e.PctIngresos)
		}
		filas = append(filas, []celda{
			c(e.Categoria), c(strings.ToLower(e.Clase)), {texto: dinero(d.moneda, e.Valor), negrita: true},
			{texto: porcentaje(e.PctEgresos), barra: e.PctEgresos / 100}, c(pi), c(dinero(d.moneda, e.Anterior)),
			{texto: variacion(e.VariacionPct), color: colorPtr(e.VariacionPct, false)},
		})
	}
	d.tabla(cols, filas, nil)
}

// ── Personal ────────────────────────────────────────────────────────────────────

func (d *doc) resumenPersonal(r models.ResumenPersonal) {
	d.pares([][2]string{
		{"Atenciones", cantidad(float64(r.Atenciones)) + conVariacion(r.VariacionAtencionesPct)},
		{"Atenciones antes", cantidad(float64(r.AtencionesAnterior))},
		{"Personas que atendieron", cantidad(float64(r.Personas))},
		{"Atenciones por persona", decimal1(r.AtencionesPorPersona)},
		{"Horas atendidas", decimal1(float64(r.MinutosAtendidos) / 60)},
		{"Costo laboral del periodo", dinero(d.moneda, r.CostoLaboral)},
	})
}

// conVariacion agrega "  (+12,3 %)" si hay con que comparar.
func conVariacion(v *float64) string {
	if v == nil {
		return ""
	}
	return "  (" + variacion(v) + ")"
}

func (d *doc) rankingPersonal(ranking []models.PersonaPeriodo) {
	if len(ranking) == 0 {
		d.vacio("Sin atenciones registradas en el periodo.")
		return
	}
	cols := []col{
		{"#", 6, "R"}, {"Persona", 40, "L"}, {"Atenc.", 14, "R"}, {"Antes", 13, "R"}, {"Var.", 16, "R"},
		{"Part.", 24, "L"}, {"Días", 11, "R"}, {"Aten/día", 14, "R"}, {"Clientes", 15, "R"}, {"Servicio más hecho", 33, "L"},
	}
	filas := [][]celda{}
	for _, p := range ranking {
		top := "—"
		if p.ServicioTop != "" {
			top = fmt.Sprintf("%s (%d)", p.ServicioTop, p.ServicioTopCantidad)
		}
		filas = append(filas, []celda{
			c(fmt.Sprint(p.Posicion)), c(p.Nombre), {texto: cantidad(float64(p.Atenciones)), negrita: true},
			c(cantidad(float64(p.AtencionesAnterior))),
			{texto: variacion(p.VariacionAtencionesPct), color: colorPtr(p.VariacionAtencionesPct, true)},
			{texto: porcentaje(p.ParticipacionPct), barra: p.ParticipacionPct / 100},
			c(cantidad(float64(p.DiasTrabajados))), c(decimal1(p.AtencionesPorDia)), c(cantidad(float64(p.ClientesDistintos))), c(top),
		})
	}
	d.tabla(cols, filas, nil)
}

// serviciosPorPersona lista, para cada persona, todos los servicios que atendio y cuantas veces (sin recortar).
// Cada persona abre con una fila resaltada con su total.
func (d *doc) serviciosPorPersona(ranking []models.PersonaPeriodo) {
	cols := []col{{"Persona", 50, "L"}, {"Servicio", 82, "L"}, {"Veces", 18, "R"}, {"Part. de sus atenciones", 36, "L"}}
	filas := [][]celda{}
	cabeceras := map[int]bool{}
	for _, p := range ranking {
		cabeceras[len(filas)] = true
		filas = append(filas, []celda{
			{texto: p.Nombre, negrita: true}, {texto: "Total", negrita: true},
			{texto: cantidad(float64(p.Atenciones)), negrita: true}, c(""),
		})
		for _, s := range p.Servicios {
			filas = append(filas, []celda{
				c(""), c(s.Servicio), c(cantidad(float64(s.Atenciones))),
				{texto: porcentaje(s.ParticipacionPct), barra: s.ParticipacionPct / 100},
			})
		}
	}
	d.tabla(cols, filas, func(i int) (bool, bool) { return cabeceras[i], false })
}

// barrasPersonal dibuja las atenciones de cada persona en barras horizontales.
func (d *doc) barrasPersonal(ranking []models.PersonaPeriodo) {
	maximo := 0.0
	for _, p := range ranking {
		maximo = math.Max(maximo, float64(p.Atenciones))
	}
	if maximo <= 0 {
		return
	}
	const alto = 5.0
	etiqueta, valor := 44.0, 30.0
	ancho := util - etiqueta - valor
	for _, p := range ranking {
		d.asegurar(alto + 1)
		y := d.pdf.GetY()
		d.fuente("", 7.5)
		d.color(colTexto)
		d.pdf.SetXY(margen, y)
		d.pdf.CellFormat(etiqueta, alto, d.ajustar(p.Nombre, etiqueta), "", 0, "L", false, 0, "")
		d.relleno(colAcento)
		d.pdf.Rect(margen+etiqueta, y+0.9, math.Max(ancho*float64(p.Atenciones)/maximo, 0.3), alto-1.8, "F")
		d.fuente("B", 7.5)
		d.pdf.SetXY(margen+etiqueta+ancho, y)
		d.pdf.CellFormat(valor, alto, d.tr(fmt.Sprintf("%s (%s)", cantidad(float64(p.Atenciones)), porcentaje(p.ParticipacionPct))), "", 0, "R", false, 0, "")
		d.pdf.SetXY(margen, y+alto)
	}
	d.pdf.Ln(2)
}

func (d *doc) personal() {
	p := d.rep.Personal
	d.seccion("Atenciones del personal", "Cuántas atenciones hizo cada persona y de qué servicios, comparado con "+d.principal()+
		". Se mide por atenciones y no por dinero porque el precio de un servicio cambia según la dosis, el paquete o el descuento. "+
		"Costo laboral: planilla o sueldo prorrateado.")
	d.resumenPersonal(p.Resumen)
	if len(p.Ranking) > 0 {
		d.subtitulo("Atenciones por persona")
		d.barrasPersonal(p.Ranking)
		d.subtitulo("Ranking del equipo por atenciones")
	}
	d.rankingPersonal(p.Ranking)
	if len(p.Ranking) > 0 {
		d.subtitulo("Servicios que atendió cada persona")
		d.serviciosPorPersona(p.Ranking)
	}
	if len(p.Locales) > 1 {
		for _, l := range p.Locales {
			d.subtitulo("Personal en " + l.Local)
			d.resumenPersonal(l.Resumen)
			d.rankingPersonal(l.Ranking)
		}
	}
}

// ── Servicios, locales y clientes ───────────────────────────────────────────────

func (d *doc) servicios() {
	d.seccion("Servicios realizados", "Atenciones registradas por servicio, del más realizado al menos, comparadas con "+d.principal()+".")
	if len(d.rep.Servicios) == 0 {
		d.vacio("Sin atenciones registradas en el periodo.")
		return
	}
	cols := []col{
		{"#", 7, "R"}, {"Servicio", 58, "L"}, {"Veces", 15, "R"}, {"Antes", 15, "R"}, {"Var.", 17, "R"},
		{"Part.", 26, "L"}, {"Personas", 15, "R"}, {"Quién más lo hizo", 33, "L"},
	}
	filas := [][]celda{}
	for i, s := range d.rep.Servicios {
		filas = append(filas, []celda{
			c(fmt.Sprint(i + 1)), c(s.Servicio), {texto: cantidad(float64(s.Atenciones)), negrita: true},
			c(cantidad(float64(s.AtencionesAnterior))), {texto: variacion(s.VariacionPct), color: colorPtr(s.VariacionPct, true)},
			{texto: porcentaje(s.ParticipacionPct), barra: s.ParticipacionPct / 100}, c(cantidad(float64(s.Personas))), c(textoOGuion(s.TopNombre)),
		})
	}
	d.tabla(cols, filas, nil)
}

func (d *doc) locales() {
	d.seccion("Resultados por local", "Cada local con sus ingresos, egresos y atenciones. Los egresos generales (sin local) no se reparten.")
	if len(d.rep.Locales) == 0 {
		d.vacio("Sin movimiento por local.")
		return
	}
	cols := []col{
		{"Local", 50, "L"}, {"Ingresos", 25, "R"}, {"Var.", 15, "R"}, {"Part.", 22, "L"}, {"Egresos", 23, "R"},
		{"Utilidad", 23, "R"}, {"Margen", 14, "R"}, {"Atenc.", 14, "R"},
	}
	filas := [][]celda{}
	for _, l := range d.rep.Locales {
		v := map[string]models.IndicadorPeriodo{}
		for _, ind := range l.Indicadores {
			v[ind.Clave] = ind
		}
		ing := v["ingresos_total"]
		var varIng *float64
		if len(ing.Comparaciones) > 0 {
			varIng = ing.Comparaciones[0].VariacionPct
		}
		ut := celda{texto: dinero(d.moneda, v["utilidad_neta"].Valor)}
		if v["utilidad_neta"].Valor < 0 {
			ut.color = &colMalo
		}
		filas = append(filas, []celda{
			c(l.Local), {texto: dinero(d.moneda, ing.Valor), negrita: true}, {texto: variacion(varIng), color: colorPtr(varIng, true)},
			{texto: porcentaje(l.ParticipacionIngresosPct), barra: l.ParticipacionIngresosPct / 100},
			c(dinero(d.moneda, v["egresos_total"].Valor)), ut, c(porcentaje(v["margen_pct"].Valor)),
			c(cantidad(v["atenciones"].Valor)),
		})
	}
	d.tabla(cols, filas, nil)
}

func (d *doc) tablaIndicadores(inds []models.IndicadorPeriodo) {
	cols, _ := d.columnasComparadas("Indicador", 56, 30, false)
	filas := [][]celda{}
	for _, ind := range inds {
		fila := []celda{c(ind.Nombre), {texto: valorUnidad(d.moneda, ind.Unidad, ind.Valor), negrita: true}}
		for _, vc := range ind.Comparaciones {
			fila = append(fila, c(valorUnidad(d.moneda, ind.Unidad, vc.Valor)),
				celda{texto: textoVariacion(ind, vc), color: colorCambio(vc.Diferencia, ind.MayorEsMejor)})
		}
		filas = append(filas, fila)
	}
	d.tabla(cols, filas, nil)
}

func (d *doc) clientes() {
	cl := d.rep.Clientes
	d.seccion("Clientes y cobranza", "Indicadores agregados de clientes y lo que queda por cobrar hoy.")
	d.tablaIndicadores(cl.Indicadores)
	inv := d.rep.Inventario
	pctInsumos := "—"
	if inv.CostoInsumosPctIngresos != nil {
		pctInsumos = porcentaje(*inv.CostoInsumosPctIngresos) + " de ingresos"
	}
	d.pares([][2]string{
		{"Por cobrar a clientes hoy", dinero(d.moneda, cl.PorCobrar)},
		{"Clientes con deuda", cantidad(float64(cl.ClientesConDeuda))},
		{"Saldo a favor de clientes (anticipos)", dinero(d.moneda, cl.SaldoAFavor)},
		{"Insumos consumidos (costo)", dinero(d.moneda, inv.CostoInsumos) + " (" + pctInsumos + ")"},
		{"Valor del inventario hoy", dinero(d.moneda, inv.ValorStock)},
		{"Ítems en o bajo el mínimo", cantidad(float64(inv.ItemsBajoStock))},
	})
}

func (d *doc) notas() {
	d.seccion("Cómo leer este reporte", "")
	for _, n := range d.rep.Notas {
		d.asegurar(10)
		d.fuente("", 8.2)
		d.color(colTexto)
		d.pdf.SetX(margen)
		d.pdf.CellFormat(4, 4.4, d.tr("•"), "", 0, "L", false, 0, "")
		d.pdf.MultiCell(util-4, 4.4, d.tr(n), "", "L", false)
	}
}
