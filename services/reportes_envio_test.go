package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

type generadorFake struct {
	pedidos []string
	err     error
}

func (g *generadorFake) GenerarReporteCtx(_ context.Context, tipo, fecha string) (*models.ReportePeriodico, error) {
	g.pedidos = append(g.pedidos, tipo+"@"+fecha)
	if g.err != nil {
		return nil, g.err
	}
	plan, err := planificarReporte(tipo, dia(fecha))
	if err != nil {
		return nil, err
	}
	return &models.ReportePeriodico{
		Version: 1, Tipo: tipo, Titulo: plan.titulo, Moneda: "Bs",
		Desde: plan.actual.desde.Format(fechaISO), Hasta: plan.actual.hasta.Format(fechaISO),
		Comparaciones: []models.PeriodoComparado{{Clave: "anterior", Etiqueta: plan.comparaciones[0].etiqueta}},
		Indicadores: []models.IndicadorPeriodo{{Clave: "ingresos_total", Nombre: "Ingresos totales", Unidad: "moneda",
			MayorEsMejor: true, Valor: 1850.5, Comparaciones: []models.ValorComparado{{Clave: "anterior", Valor: 1500, Diferencia: 350.5}}}},
	}, nil
}

type historialFake struct {
	enviados map[string]string // tipo|desde -> estado (solo automaticos)
	manuales int
	estados  map[int]string
	errores  map[int]string
	sig      int
}

func nuevoHistorial() *historialFake {
	return &historialFake{enviados: map[string]string{}, estados: map[int]string{}, errores: map[int]string{}}
}

func (h *historialFake) ReclamarAutomatico(tipo string, desde, _ time.Time, _ string, forzar bool) (int, pgsqlrepo.EstadoReclamo, error) {
	k := tipo + "|" + desde.Format(fechaISO)
	switch e := h.enviados[k]; {
	case e == "ENVIANDO":
		return 0, pgsqlrepo.ReclamoEnCurso, nil
	case e == "ENVIADO" && !forzar:
		return 0, pgsqlrepo.ReclamoYaEnviado, nil
	}
	h.sig++
	h.enviados[k] = "ENVIANDO"
	h.estados[h.sig] = k
	return h.sig, pgsqlrepo.ReclamoOtorgado, nil
}
func (h *historialFake) RegistrarManual(string, time.Time, time.Time, string, *string) (int, error) {
	h.sig++
	h.manuales++
	return h.sig, nil
}
func (h *historialFake) MarcarEnviado(id int) error {
	if k, ok := h.estados[id]; ok {
		h.enviados[k] = "ENVIADO"
	}
	return nil
}
func (h *historialFake) MarcarError(id int, motivo string) error {
	if k, ok := h.estados[id]; ok {
		h.enviados[k] = "ERROR"
	}
	h.errores[id] = motivo
	return nil
}
func (h *historialFake) Listar(pgsqlrepo.FiltroEnvios) ([]pgsqlrepo.EnvioReporteFila, error) {
	return nil, nil
}
func (h *historialFake) Contar(pgsqlrepo.FiltroEnvios) (int, error) { return 0, nil }

type correoFake struct {
	enviados []MensajeCorreo
	err      error
}

func (c *correoFake) Enviar(m MensajeCorreo) error {
	if c.err != nil {
		return c.err
	}
	c.enviados = append(c.enviados, m)
	return nil
}

func servicioEnvio(gen *generadorFake, hist *historialFake, correo *correoFake) *ReportesEnvioService {
	s := NewReportesEnvioService(gen, hist)
	s.Correo = correo
	s.Destinatarios = []string{"atrevidafit.21@gmail.com"}
	s.Habilitado = true
	return s
}

// 22:00 en La Paz del domingo 29 de noviembre = 02:00 UTC del lunes 30.
var domingo22h = time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)

func TestJobDelDomingoEnviaDiarioYSemanalUnaSolaVez(t *testing.T) {
	gen, hist, correo := &generadorFake{}, nuevoHistorial(), &correoFake{}
	s := servicioEnvio(gen, hist, correo)

	res, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Tipo != ReporteDiario || res[0].Estado != "ENVIADO" || res[1].Tipo != ReporteSemanal || res[1].Estado != "ENVIADO" {
		t.Fatalf("resultados = %+v", res)
	}
	if res[0].Desde != "2026-11-29" || res[1].Desde != "2026-11-23" || res[1].Hasta != "2026-11-29" {
		t.Fatalf("rangos = %+v", res)
	}
	// Un correo por reporte, con su asunto y sus dos adjuntos.
	if len(correo.enviados) != 2 || correo.enviados[0].Asunto != "[Atrevida] Reporte diario 2026-11-29" ||
		correo.enviados[1].Asunto != "[Atrevida] Reporte semanal 2026-11-23 al 2026-11-29" {
		t.Fatalf("correos = %+v", correo.enviados)
	}
	adj := correo.enviados[0].Adjuntos
	if len(adj) != 2 || adj[0].Nombre != "reporte-diario-2026-11-29.pdf" || !bytes.HasPrefix(adj[0].Datos, []byte("%PDF-")) ||
		adj[1].Nombre != "reporte-diario-2026-11-29.json" || adj[1].Tipo != "application/json" {
		t.Fatalf("adjuntos = %v / %v", adj[0].Nombre, adj[1].Nombre)
	}
	var rep models.ReportePeriodico
	if err := json.Unmarshal(adj[1].Datos, &rep); err != nil || rep.Tipo != ReporteDiario || rep.Version != 1 {
		t.Fatalf("el JSON adjunto debe ser el reporte: %v %+v", err, rep)
	}
	if !strings.Contains(correo.enviados[0].Texto, "- Ingresos totales: Bs 1.850,50 (antes Bs 1.500,00)") {
		t.Fatalf("cuerpo = %s", correo.enviados[0].Texto)
	}

	// Un reintento del Scheduler (o una segunda invocacion) no vuelve a enviar.
	res, err = s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{})
	if err != nil {
		t.Fatal(err)
	}
	if len(correo.enviados) != 2 || res[0].Estado != "OMITIDO" || res[1].Estado != "OMITIDO" {
		t.Fatalf("no debe reenviar: %+v, correos=%d", res, len(correo.enviados))
	}
	// Forzado si reenvia.
	if _, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{Forzar: true, Tipos: []string{"diario"}}); err != nil {
		t.Fatal(err)
	}
	if len(correo.enviados) != 3 {
		t.Fatalf("forzado debe reenviar: correos=%d", len(correo.enviados))
	}
}

func TestJobDeFinDeMesEnviaElMensual(t *testing.T) {
	gen, hist, correo := &generadorFake{}, nuevoHistorial(), &correoFake{}
	s := servicioEnvio(gen, hist, correo)
	// Lunes 30 de noviembre a las 22:00 en La Paz.
	res, err := s.EjecutarProgramado(context.Background(), time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC), OpcionesEjecucion{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[1].Tipo != ReporteMensual || res[1].Desde != "2026-11-01" || res[1].Hasta != "2026-11-30" {
		t.Fatalf("resultados = %+v", res)
	}
	if correo.enviados[1].Asunto != "[Atrevida] Reporte mensual 2026-11" || correo.enviados[1].Adjuntos[0].Nombre != "reporte-mensual-2026-11.pdf" {
		t.Fatalf("correo mensual = %q %q", correo.enviados[1].Asunto, correo.enviados[1].Adjuntos[0].Nombre)
	}
}

func TestJobQueFallaQuedaConErrorYSeReintentaDespues(t *testing.T) {
	gen, hist, correo := &generadorFake{}, nuevoHistorial(), &correoFake{err: errors.New("el servidor de correo rechazo el usuario")}
	s := servicioEnvio(gen, hist, correo)
	res, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{Tipos: []string{"diario"}})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Estado != "ERROR" || !strings.Contains(hist.errores[res[0].EnvioID], "rechazo el usuario") {
		t.Fatalf("resultado = %+v, errores = %v", res, hist.errores)
	}
	// Al reintentar, como quedo en ERROR, se vuelve a intentar y ahora sale.
	correo.err = nil
	res, err = s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{Tipos: []string{"diario"}})
	if err != nil || res[0].Estado != "ENVIADO" || len(correo.enviados) != 1 {
		t.Fatalf("reintento = %+v err=%v correos=%d", res, err, len(correo.enviados))
	}
}

func TestJobDeshabilitadoNoEnviaNada(t *testing.T) {
	correo := &correoFake{}
	s := servicioEnvio(&generadorFake{}, nuevoHistorial(), correo)
	s.Habilitado = false
	if _, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{}); !errors.Is(err, ErrReportesDeshabilitados) || len(correo.enviados) != 0 {
		t.Fatalf("err = %v, correos = %d", err, len(correo.enviados))
	}
}

func TestSinCuentaDeCorreoElEnvioQuedaConError(t *testing.T) {
	hist := nuevoHistorial()
	s := servicioEnvio(&generadorFake{}, hist, nil)
	s.Correo = &SMTPCorreo{} // sin usuario ni clave
	res, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{Tipos: []string{"diario"}})
	if err != nil || res[0].Estado != "ERROR" || !strings.Contains(res[0].Detalle, "SMTP_APP_PASSWORD") {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

func TestEnvioManualSiempreEnviaYNoAceptaFechasFuturas(t *testing.T) {
	hist, correo := nuevoHistorial(), &correoFake{}
	s := servicioEnvio(&generadorFake{}, hist, correo)
	s.Ahora = func() time.Time { return domingo22h }
	s.Habilitado = false // el envio manual no depende del automatico
	res, err := s.EnviarManual(context.Background(), "semanal", "2026-11-25", "admin")
	if err != nil || res.Estado != "ENVIADO" || res.Desde != "2026-11-23" || hist.manuales != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if !strings.Contains(correo.enviados[0].Texto, "Enviado a pedido desde el panel por admin.") {
		t.Fatalf("cuerpo = %s", correo.enviados[0].Texto)
	}
	if _, err := s.EnviarManual(context.Background(), "diario", "2026-12-05", "admin"); err == nil || !strings.Contains(err.Error(), "futura") {
		t.Fatalf("fecha futura: err = %v", err)
	}
}

func TestMensajeMIMETieneTextoYAdjuntosLegibles(t *testing.T) {
	m := MensajeCorreo{
		Para: []string{"atrevidafit.21@gmail.com"}, Asunto: "[Atrevida] Reporte diario — señal",
		Texto:    "Hola\nIngresos: Bs 1.850,50 (+23,4 %)",
		Adjuntos: []Adjunto{{Nombre: "reporte.pdf", Tipo: "application/pdf", Datos: bytes.Repeat([]byte("%PDF-1.3 x"), 50)}},
	}
	crudo, err := construirMIME("atrevidafit.21@gmail.com", m, domingo22h, "smtp.gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(crudo))
	if err != nil {
		t.Fatal(err)
	}
	asunto, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if asunto != m.Asunto {
		t.Fatalf("asunto = %q", asunto)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	lector := multipart.NewReader(msg.Body, params["boundary"])
	texto, err := lector.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	cuerpo, _ := io.ReadAll(texto) // multipart decodifica quoted-printable
	if !strings.Contains(string(cuerpo), "Bs 1.850,50 (+23,4 %)") {
		t.Fatalf("texto = %q", cuerpo)
	}
	adj, err := lector.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if adj.FileName() != "reporte.pdf" {
		t.Fatalf("adjunto = %q", adj.FileName())
	}
}

// Un servidor que no ofrece STARTTLS: no se envia en claro (la contrasena viajaria sin cifrar).
func TestSMTPNoEnviaSinCifrado(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.WriteString(conn, "220 prueba ESMTP\r\n")
		buf := make([]byte, 512)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			linea := strings.ToUpper(string(buf[:n]))
			switch {
			case strings.HasPrefix(linea, "EHLO"):
				io.WriteString(conn, "250-prueba\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(linea, "QUIT"):
				io.WriteString(conn, "221 chao\r\n")
				return
			default:
				io.WriteString(conn, "250 ok\r\n")
			}
		}
	}()
	host, puerto, _ := net.SplitHostPort(ln.Addr().String())
	c := &SMTPCorreo{Config: ConfigCorreo{Host: host, Puerto: puerto, Usuario: "a@b.c", Clave: "secreta-123"}, Timeout: 5 * time.Second}
	err = c.Enviar(MensajeCorreo{Para: []string{"a@b.c"}, Asunto: "x", Texto: "y"})
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") || strings.Contains(err.Error(), "secreta-123") {
		t.Fatalf("err = %v", err)
	}
}

func TestJobSinTiempoDejaPendienteYElReintentoLoEnvia(t *testing.T) {
	gen, hist, correo := &generadorFake{}, nuevoHistorial(), &correoFake{}
	s := servicioEnvio(gen, hist, correo)
	// Al Lambda le queda 1 segundo: el primer reporte se intenta igual (si no, nunca avanzaria), el segundo exige al
	// menos 2 s y queda pendiente.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	res, err := s.EjecutarProgramado(ctx, domingo22h, OpcionesEjecucion{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Estado != "ENVIADO" || res[1].Estado != "PENDIENTE" || len(correo.enviados) != 1 || !RequiereReintento(res) {
		t.Fatalf("resultados = %+v correos = %d", res, len(correo.enviados))
	}
	// El reintento del Scheduler envia el que falto y no repite el que ya salio.
	res, err = s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{})
	if err != nil || res[0].Estado != "OMITIDO" || res[1].Estado != "ENVIADO" || len(correo.enviados) != 2 || RequiereReintento(res) {
		t.Fatalf("reintento = %+v err = %v", res, err)
	}
}

func TestJobConEnvioEnCursoPideReintento(t *testing.T) {
	hist := nuevoHistorial()
	hist.enviados["diario|2026-11-29"] = "ENVIANDO"
	s := servicioEnvio(&generadorFake{}, hist, &correoFake{})
	res, err := s.EjecutarProgramado(context.Background(), domingo22h, OpcionesEjecucion{Tipos: []string{"diario"}})
	if err != nil || res[0].Estado != "EN_CURSO" || !RequiereReintento(res) {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}
