package services

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// ConfigCorreo es la cuenta con la que se envian los correos (Gmail con contrasena de aplicacion).
type ConfigCorreo struct {
	Host    string
	Puerto  string
	Usuario string
	// Clave es la contrasena de aplicacion; nunca se escribe en logs ni en errores.
	Clave string
	// Remitente es la direccion del From; vacio = Usuario.
	Remitente string
}

// Configurado dice si hay datos suficientes para enviar.
func (c ConfigCorreo) Configurado() bool {
	return strings.TrimSpace(c.Host) != "" && strings.TrimSpace(c.Usuario) != "" && strings.TrimSpace(c.Clave) != ""
}

func (c ConfigCorreo) remitente() string {
	if r := strings.TrimSpace(c.Remitente); r != "" {
		return r
	}
	return strings.TrimSpace(c.Usuario)
}

// Adjunto es un archivo del correo.
type Adjunto struct {
	Nombre string
	Tipo   string
	Datos  []byte
}

// MensajeCorreo es un correo de texto con adjuntos.
type MensajeCorreo struct {
	Para     []string
	Asunto   string
	Texto    string
	Adjuntos []Adjunto
}

// EnviadorCorreo envia un correo.
type EnviadorCorreo interface {
	Enviar(m MensajeCorreo) error
}

// ErrCorreoNoConfigurado: faltan SMTP_HOST, SMTP_USER o SMTP_APP_PASSWORD.
var ErrCorreoNoConfigurado = errors.New("correo no configurado: faltan SMTP_USER o SMTP_APP_PASSWORD en el servidor")

// SMTPCorreo envia por SMTP con TLS: STARTTLS en el puerto 587 o TLS directo en el 465.
type SMTPCorreo struct {
	Config ConfigCorreo
	// Timeout de toda la conversacion con el servidor (30 s si es 0).
	Timeout time.Duration
}

func (s *SMTPCorreo) Enviar(m MensajeCorreo) error {
	cfg := s.Config
	if !cfg.Configurado() {
		return ErrCorreoNoConfigurado
	}
	if len(m.Para) == 0 {
		return errors.New("el correo no tiene destinatarios")
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	host := strings.TrimSpace(cfg.Host)
	puerto := strings.TrimSpace(cfg.Puerto)
	if puerto == "" {
		puerto = "587"
	}
	from := cfg.remitente()
	datos, err := construirMIME(from, m, time.Now(), host)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(host, puerto)
	dialer := &net.Dialer{Timeout: timeout}
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if puerto == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("no se pudo conectar con el servidor de correo %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("el servidor de correo no respondio: %w", err)
	}
	defer cl.Close()
	if puerto != "465" {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("el servidor de correo no ofrece STARTTLS: no se envia sin cifrar")
		}
		if err := cl.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("no se pudo cifrar la conexion con el servidor de correo: %w", err)
		}
	}
	if err := cl.Auth(smtp.PlainAuth("", strings.TrimSpace(cfg.Usuario), cfg.Clave, host)); err != nil {
		// Gmail responde 535 si la contrasena de aplicacion esta mal o fue revocada. No se incluye la clave.
		return fmt.Errorf("el servidor de correo rechazo el usuario o la contrasena de aplicacion: %v", err)
	}
	if err := cl.Mail(from); err != nil {
		return fmt.Errorf("el servidor de correo rechazo el remitente: %w", err)
	}
	for _, para := range m.Para {
		if err := cl.Rcpt(strings.TrimSpace(para)); err != nil {
			return fmt.Errorf("el servidor de correo rechazo el destinatario %s: %w", para, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return fmt.Errorf("no se pudo enviar el correo: %w", err)
	}
	if _, err := w.Write(datos); err != nil {
		return fmt.Errorf("no se pudo enviar el correo: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("el servidor de correo no acepto el mensaje: %w", err)
	}
	return cl.Quit()
}

// construirMIME arma el mensaje: texto en UTF-8 y los adjuntos en base64.
func construirMIME(from string, m MensajeCorreo, fecha time.Time, dominio string) ([]byte, error) {
	var aleatorio [12]byte
	if _, err := rand.Read(aleatorio[:]); err != nil {
		return nil, err
	}
	frontera := "atrevida-" + hex.EncodeToString(aleatorio[:])
	var b bytes.Buffer
	cab := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	cab("From", from)
	cab("To", strings.Join(m.Para, ", "))
	cab("Subject", mime.QEncoding.Encode("utf-8", m.Asunto))
	cab("Date", fecha.Format(time.RFC1123Z))
	cab("Message-ID", "<"+hex.EncodeToString(aleatorio[:])+"@"+dominio+">")
	cab("MIME-Version", "1.0")
	cab("Content-Type", `multipart/mixed; boundary="`+frontera+`"`)
	b.WriteString("\r\n")

	b.WriteString("--" + frontera + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	qp := quotedprintable.NewWriter(&b)
	if _, err := qp.Write([]byte(strings.ReplaceAll(m.Texto, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	b.WriteString("\r\n")

	for _, a := range m.Adjuntos {
		nombre := mime.QEncoding.Encode("utf-8", a.Nombre)
		b.WriteString("--" + frontera + "\r\n")
		b.WriteString(`Content-Type: ` + a.Tipo + `; name="` + nombre + "\"\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n")
		b.WriteString(`Content-Disposition: attachment; filename="` + nombre + "\"\r\n\r\n")
		codificado := base64.StdEncoding.EncodeToString(a.Datos)
		for len(codificado) > 76 {
			b.WriteString(codificado[:76] + "\r\n")
			codificado = codificado[76:]
		}
		b.WriteString(codificado + "\r\n")
	}
	b.WriteString("--" + frontera + "--\r\n")
	return b.Bytes(), nil
}
