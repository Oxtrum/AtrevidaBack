package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"atrevida-agenda-api/services"
)

// EventoJob es el evento con el que EventBridge Scheduler invoca directo al Lambda. Ejemplo del payload del schedule:
//
//	{"job":"reportes","programado":"<aws.scheduler.scheduled-time>"}
//
// Scheduler reemplaza <aws.scheduler.scheduled-time> por la hora programada (UTC); asi un reintento despues de
// medianoche sigue reportando el dia correcto.
type EventoJob struct {
	Job string `json:"job"`
	// Programado es la hora programada (RFC 3339). Vacia o invalida = ahora.
	Programado string `json:"programado,omitempty"`
	// Fecha (YYYY-MM-DD) para reportar otro dia; vacia = el de Programado.
	Fecha string `json:"fecha,omitempty"`
	// Tipos a enviar; vacio = los que tocan ese dia.
	Tipos []string `json:"tipos,omitempty"`
	// Forzar reenvia aunque ya se haya enviado.
	Forzar bool `json:"forzar,omitempty"`
}

// ResultadoJob es lo que devuelve la invocacion (se ve en la consola de Lambda y en CloudWatch).
type ResultadoJob struct {
	Job        string                    `json:"job"`
	Mensaje    string                    `json:"mensaje,omitempty"`
	Resultados []services.ResultadoEnvio `json:"resultados,omitempty"`
}

// EjecutarEventoJob atiende un evento directo. esJob=false si el payload no es un job (es una peticion HTTP de API
// Gateway) y debe seguir por el router. Si algun reporte quedo sin enviar (fallo, otro proceso lo esta enviando o no
// alcanzo el tiempo de esta invocacion) devuelve error para que el Scheduler reintente: los ya enviados no se repiten.
// ctx trae el limite de tiempo de la invocacion.
func EjecutarEventoJob(ctx context.Context, jobs *Jobs, payload []byte) (resultado any, esJob bool, err error) {
	var ev EventoJob
	if err := json.Unmarshal(payload, &ev); err != nil || strings.TrimSpace(ev.Job) == "" {
		return nil, false, nil
	}
	switch strings.ToLower(strings.TrimSpace(ev.Job)) {
	case "reportes":
		if jobs == nil || jobs.Reportes == nil {
			return nil, true, errors.New("job reportes no disponible")
		}
		programado := time.Time{}
		if t, errFecha := time.Parse(time.RFC3339, strings.TrimSpace(ev.Programado)); errFecha == nil {
			programado = t
		}
		resultados, err := jobs.Reportes.EjecutarProgramado(ctx, programado, services.OpcionesEjecucion{
			Fecha: ev.Fecha, Tipos: ev.Tipos, Forzar: ev.Forzar,
		})
		if errors.Is(err, services.ErrReportesDeshabilitados) {
			// Apagado a proposito: no es un fallo y no debe reintentarse.
			log.Printf("[reportes] %v", err)
			return ResultadoJob{Job: "reportes", Mensaje: err.Error()}, true, nil
		}
		if err != nil {
			return nil, true, err
		}
		out := ResultadoJob{Job: "reportes", Resultados: resultados}
		if services.RequiereReintento(resultados) {
			detalle, _ := json.Marshal(out)
			return out, true, fmt.Errorf("quedaron reportes sin enviar; el Scheduler reintenta: %s", detalle)
		}
		return out, true, nil
	case "stock":
		// {"job":"stock"}: revisa el bajo stock y avisa lo que aun no se aviso. Util como red de seguridad (por ejemplo cada
		// hora) si el stock puede cambiar fuera de la API.
		if jobs == nil || jobs.AlertasStock == nil {
			return nil, true, errors.New("job stock no disponible")
		}
		n, err := jobs.AlertasStock.Revisar()
		if err != nil {
			return nil, true, err
		}
		return ResultadoJob{Job: "stock", Mensaje: fmt.Sprintf("%d item(s) con bajo stock avisados", n)}, true, nil
	default:
		return nil, true, fmt.Errorf("job desconocido: %q", ev.Job)
	}
}
