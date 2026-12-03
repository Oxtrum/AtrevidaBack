package reportespdf

import (
	"strings"

	"atrevida-agenda-api/models"
)

// clavesResumenCorreo son los indicadores que van en el cuerpo del correo, en este orden.
var clavesResumenCorreo = []string{
	"ingresos_total", "egresos_total", "utilidad_neta", "margen_pct", "ticket_promedio",
	"atenciones", "atenciones_por_persona", "clientes_atendidos",
}

// maxHallazgosCorreo es cuantas conclusiones van en el cuerpo del correo; el PDF trae todas.
const maxHallazgosCorreo = 6

// ResumenTexto es el cuerpo del correo: los numeros principales con su variacion contra la comparacion principal y
// las conclusiones mas importantes.
func ResumenTexto(rep *models.ReportePeriodico, nombrePDF, nombreJSON, cuandoSeEnvia string) string {
	moneda := rep.Moneda
	if moneda == "" {
		moneda = "Bs"
	}
	var b strings.Builder
	b.WriteString(rep.Titulo + "\n")
	b.WriteString("Periodo: " + periodoTexto(rep.Desde, rep.Hasta) + "\n")
	principal := ""
	if len(rep.Comparaciones) > 0 {
		principal = rep.Comparaciones[0].Etiqueta
		b.WriteString("Comparado con: " + principal + "\n")
	}

	b.WriteString("\nIndicadores clave:\n")
	porClave := map[string]models.IndicadorPeriodo{}
	for _, ind := range rep.Indicadores {
		porClave[ind.Clave] = ind
	}
	for _, clave := range clavesResumenCorreo {
		ind, ok := porClave[clave]
		if !ok {
			continue
		}
		linea := "- " + ind.Nombre + ": " + valorUnidad(moneda, ind.Unidad, ind.Valor)
		if len(ind.Comparaciones) > 0 {
			vc := ind.Comparaciones[0]
			if ind.Unidad == "porcentaje" {
				linea += " (" + diferenciaPuntos(vc.Diferencia) + ")"
			} else if vc.VariacionPct != nil {
				linea += " (" + variacion(vc.VariacionPct) + ")"
			} else {
				linea += " (antes " + valorUnidad(moneda, ind.Unidad, vc.Valor) + ")"
			}
		}
		b.WriteString(linea + "\n")
	}
	if principal != "" {
		b.WriteString("Las variaciones entre paréntesis son contra: " + principal + ".\n")
	}

	if len(rep.Hallazgos) > 0 {
		b.WriteString("\nLo más importante:\n")
		for i, h := range rep.Hallazgos {
			if i == maxHallazgosCorreo {
				b.WriteString("- (el PDF trae el resto)\n")
				break
			}
			prefijo := "- "
			if h.Tipo == "alerta" {
				prefijo = "- ATENCIÓN: "
			}
			b.WriteString(prefijo + h.Texto + "\n")
		}
	}

	b.WriteString("\nAdjuntos:\n")
	b.WriteString("- " + nombrePDF + ": el reporte completo para leer.\n")
	b.WriteString("- " + nombreJSON + ": los mismos datos en formato JSON, para analizarlos con IA o en una planilla.\n")
	if cuandoSeEnvia != "" {
		b.WriteString("\n" + cuandoSeEnvia + "\n")
	}
	return b.String()
}
