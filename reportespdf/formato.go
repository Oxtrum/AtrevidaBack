package reportespdf

import (
	"fmt"
	"math"
	"strings"
)

// miles separa los miles con punto, como en el panel (es-BO).
func miles(entero int64) string {
	neg := entero < 0
	if neg {
		entero = -entero
	}
	s := fmt.Sprintf("%d", entero)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// numero formatea con dos decimales: 1.234,50.
func numero(v float64) string {
	c := int64(math.Round(v * 100))
	neg := c < 0
	if neg {
		c = -c
	}
	s := fmt.Sprintf("%s,%02d", miles(c/100), c%100)
	if neg {
		return "-" + s
	}
	return s
}

// dinero formatea un monto con su moneda: Bs 1.234,50.
func dinero(moneda string, v float64) string { return moneda + " " + numero(v) }

// cantidad formatea un entero: 1.234.
func cantidad(v float64) string { return miles(int64(math.Round(v))) }

// decimal1 formatea con un decimal: 12,5.
func decimal1(v float64) string {
	c := int64(math.Round(v * 10))
	neg := c < 0
	if neg {
		c = -c
	}
	s := fmt.Sprintf("%s,%d", miles(c/10), c%10)
	if neg {
		return "-" + s
	}
	return s
}

// porcentaje: 12,5 %.
func porcentaje(v float64) string { return decimal1(v) + " %" }

// variacion: +12,5 % / -3,0 % / — si no hay base para comparar.
func variacion(v *float64) string {
	if v == nil {
		return "—"
	}
	signo := ""
	if *v > 0 {
		signo = "+"
	}
	return signo + decimal1(*v) + " %"
}

// diferenciaPuntos: +2,1 pts.
func diferenciaPuntos(v float64) string {
	signo := ""
	if v > 0.04 {
		signo = "+"
	}
	return signo + decimal1(v) + " pts"
}

// valorUnidad formatea un valor segun su unidad (moneda, cantidad o porcentaje).
func valorUnidad(moneda, unidad string, v float64) string {
	switch unidad {
	case "moneda":
		return dinero(moneda, v)
	case "porcentaje":
		return porcentaje(v)
	case "decimal":
		return decimal1(v)
	default:
		return cantidad(v)
	}
}

// fechaCorta: 2026-11-29 -> 29/11/2026.
func fechaCorta(iso string) string {
	if len(iso) < 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7] + "/" + iso[0:4]
}

// periodoTexto: un dia o "del 23/11/2026 al 29/11/2026".
func periodoTexto(desde, hasta string) string {
	if desde == hasta {
		return fechaCorta(desde)
	}
	return "del " + fechaCorta(desde) + " al " + fechaCorta(hasta)
}

func siNo(v bool) string {
	if v {
		return "Sí"
	}
	return "No"
}

func textoOGuion(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func ptrTexto(s *string) string {
	if s == nil {
		return "—"
	}
	return textoOGuion(*s)
}
