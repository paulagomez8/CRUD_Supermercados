package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"math/rand"
	"net/url"
	"strconv"
	"strings"
	"time"

	"servidorsuper/config"

	"github.com/fasthttp/router"
	"github.com/valyala/fasthttp"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"

	_ "github.com/go-sql-driver/mysql"
)

var templates *template.Template

type App struct {
	db *sql.DB
}

func (a *App) testDB(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		ctx.SetBodyString("No autenticado")
		return
	}

	rows, err := a.db.Query(`
		SELECT c.id_cat, c.nombre, s.nombre 
		FROM categorias c 
		JOIN supermercados s ON c.id_sup = s.Id_sup 
		WHERE s.id_user = ? 
		ORDER BY s.nombre, c.nombre`,
		userID,
	)
	if err != nil {
		log.Printf("Error en testDB - query fallida (userID: %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error en la consulta a la base de datos")
		return
	}
	defer rows.Close()

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Categorías asociadas al usuario ID %d:\n\n", userID))

	found := false
	for rows.Next() {
		var idCat int
		var nombreCat, nombreSuper string
		if err := rows.Scan(&idCat, &nombreCat, &nombreSuper); err != nil {
			log.Printf("Error al escanear fila en testDB: %v", err)
			continue
		}
		sb.WriteString(fmt.Sprintf("- ID: %d | Categoría: %s | Supermercado: %s\n", idCat, nombreCat, nombreSuper))
		found = true
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en testDB: %v", err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error al procesar los resultados")
		return
	}

	if !found {
		sb.WriteString("No se encontraron categorías para este usuario (o las tablas están vacías).\n")
	}

	ctx.SetContentType("text/plain; charset=utf-8")
	ctx.SetBodyString(sb.String())
}
func formatearPrecio(precio float64) string {
	s := strconv.FormatInt(int64(precio), 10)
	if s == "0" {
		return "0"
	}

	var sb strings.Builder
	longitud := len(s)
	for i := 0; i < longitud; i++ {
		if i > 0 && (longitud-i)%3 == 0 {
			sb.WriteByte('.')
		}
		sb.WriteByte(s[i])
	}
	return sb.String()

}
func main() {
	// Conexión a la base de datos (se cierra automáticamente al salir)
	db := config.Connect()
	defer db.Close()

	// Mapa de funciones para templates (formateo de precios)
	funcMap := template.FuncMap{
		"formatearPrecio": formatearPrecio,
	}

	// Carga de plantillas con funciones personalizadas
	var err error
	templates, err = template.New("").Funcs(funcMap).ParseGlob("templates/*.html")
	if err != nil {
		log.Fatalf("ERROR CRÍTICO: No se pudieron cargar las plantillas HTML: %v", err)
	}

	log.Printf("¡Plantillas cargadas correctamente! Encontrados: %d archivos", len(templates.Templates()))

	// Instancia de la aplicación
	app := &App{db: db}

	// Configuración del router
	r := router.New()

	// Rutas públicas (sin autenticación requerida)
	r.GET("/", app.mostrarHomeOLogin)
	r.POST("/login", app.procesarLogin)
	r.POST("/register", app.procesarRegistro)
	r.GET("/logout", app.logout)

	// Ruta de debug (solo para desarrollo - considera removerla o protegerla en prod)
	r.GET("/test-db", app.testDB)

	// Rutas protegidas (requieren autenticación vía middleware)
	r.GET("/menu", app.mostrarMenu)

	// Supermercados
	r.GET("/supermercado", app.mostrarCrearSupermercado)
	r.GET("/api/supermercado", app.mostrarapiSupermercado)
	r.POST("/crear-supermercado", app.crearSupermercado)
	r.GET("/listar-super", app.listarSupermercados)
	r.GET("/editar-super/{id}", app.mostrarEditarSupermercado)
	r.POST("/actualizar-supermercado", app.actualizarSupermercado)
	r.GET("/eliminar-super/{id}", app.eliminarSupermercado)

	// Categorías
	r.GET("/categoria", app.mostrarCrearCategoria)
	r.POST("/crear-categoria", app.crearCategoria)
	r.GET("/listar-categorias", app.seleccionarSupermercadoParaCategorias)
	r.GET("/listar-categorias-super/{id}", app.listarCategoriasPorSuper)
	r.GET("/api/categorias", app.apiCategorias) // API importante para frontend dinámico
	r.GET("/api/categorias-super/{id}", app.apiCategoriasPorSuper)
	r.GET("/editar-categoria/{id}", app.mostrarEditarCategoria)
	r.POST("/actualizar-categoria", app.actualizarCategoria)
	r.GET("/eliminar-categoria/{id}", app.eliminarCategoria)

	// Productos
	r.GET("/producto", app.mostrarCrearProducto)
	r.POST("/crear-producto", app.crearProducto)
	r.GET("/listar-productos", app.mostrarSeleccionParaProductos)
	r.GET("/listar-productos-categoria/{id}", app.listarProductosPorCategoria)
	r.GET("/api/productos-categoria/{id}", app.apiProductosPorCategoria)
	r.GET("/editar-producto/{id}", app.mostrarEditarProducto)
	r.POST("/actualizar-producto", app.actualizarProducto)
	r.GET("/eliminar-producto/{id}", app.eliminarProducto)

	// Variantes (subproductos)
	r.GET("/crear-variante/{id}", app.mostrarCrearVariante)
	r.POST("/crear-variante", app.crearVariante)
	r.GET("/editar-variante/{id}", app.mostrarEditarVariante)
	r.POST("/actualizar-variante", app.actualizarVariante)
	r.GET("/eliminar-variante/{id}", app.eliminarVariante)

	// Exportación
	r.GET("/exportar-excel", app.exportExcelHandler)

	// Servidor
	fmt.Println("Servidor corriendo en http://localhost:8088")
	log.Fatal(fasthttp.ListenAndServe(":8088", func(ctx *fasthttp.RequestCtx) {
		app.corsMiddleware(r.Handler)(ctx)
	}))
}

// ====================== HELPERS Y MIDDLEWARES ======================

func (a *App) corsMiddleware(next fasthttp.RequestHandler) fasthttp.RequestHandler {
	return func(ctx *fasthttp.RequestCtx) {
		origin := string(ctx.Request.Header.Peek("Origin"))

		if origin != "" {
			ctx.Response.Header.Set("Access-Control-Allow-Origin", origin)

			ctx.Response.Header.Set("Access-Control-Allow-Credentials", "true")

			ctx.Response.Header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH, OPTIONS")

			ctx.Response.Header.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, Accept, X-Requested-With")

			ctx.Response.Header.Set("Access-Control-Max-Age", "86400")
		}

		if string(ctx.Method()) == "OPTIONS" {
			ctx.SetStatusCode(fasthttp.StatusNoContent)
			return
		}

		next(ctx)
	}
}
func (a *App) getUserID(ctx *fasthttp.RequestCtx) (int, bool) {
	cookieID := ctx.Request.Header.Cookie("id_usr")
	cookieKey := ctx.Request.Header.Cookie("key")

	if len(cookieID) == 0 || len(cookieKey) == 0 {
		return 0, false
	}

	idStr := string(cookieID)
	userID, err := strconv.Atoi(idStr)
	if err != nil || userID <= 0 {
		log.Printf("getUserID: cookie id_usr inválida (%q): %v", idStr, err)
		return 0, false
	}

	var exists int
	err = a.db.QueryRow(`
		SELECT 1 
		FROM usuarios 
		WHERE id_usr = ? AND cookie = ?`,
		userID, string(cookieKey),
	).Scan(&exists)

	if err != nil {
		if err == sql.ErrNoRows {
			return 0, false
		}
		log.Printf("getUserID: error al validar sesión para userID %d: %v", userID, err)
		return 0, false
	}

	return userID, true
}
func (a *App) redirect(ctx *fasthttp.RequestCtx, location string) {
	if location == "" {
		location = "/"
		log.Printf("redirect: location vacía, redirigiendo a / por seguridad")
	}
	ctx.Redirect(location, fasthttp.StatusFound)
}
func (a *App) renderHTML(ctx *fasthttp.RequestCtx, name string, data any) {
	ctx.SetContentType("text/html; charset=utf-8")

	if templates == nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "<!DOCTYPE html><html><head><title>Error Crítico</title></head><body><h1>Error fatal: Plantillas no cargadas</h1><p>Contacta al administrador.</p></body></html>")
		log.Printf("ERROR CRÍTICO: templates == nil al intentar renderizar %s", name)
		return
	}

	err := templates.ExecuteTemplate(ctx, name, data)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)

		fmt.Fprintf(ctx, `
			<!DOCTYPE html>
			<html lang="es">
			<head>
				<meta charset="UTF-8">
				<title>Error al renderizar página</title>
				<style>body{font-family:sans-serif;padding:2rem;max-width:800px;margin:auto;}</style>
			</head>
			<body>
				<h1>Error al renderizar la plantilla "%s"</h1>
				<p>Lo sentimos, hubo un problema interno al generar esta página.</p>
				<p>Por favor, intenta recargar o contacta al soporte.</p>
				<hr>
				<small>Detalles del error (solo para desarrollo): %v</small>
			</body>
			</html>`, name, err)

		log.Printf("ERROR al renderizar plantilla %q: %v", name, err)
		return
	}
}

// ====================== LOGIN Y LOGOUT ======================

func (a *App) mostrarHomeOLogin(ctx *fasthttp.RequestCtx) {
	if userID, ok := a.getUserID(ctx); ok {
		log.Printf("Usuario %d ya autenticado → redirigiendo a /menu", userID)
		a.redirect(ctx, "/menu")
		return
	}
	a.renderHTML(ctx, "login.html", nil)
}
func (a *App) procesarRegistro(ctx *fasthttp.RequestCtx) {
	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	correo := strings.TrimSpace(string(ctx.PostArgs().Peek("correo")))
	password := strings.TrimSpace(string(ctx.PostArgs().Peek("password")))

	if nombre == "" || correo == "" || password == "" {
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Todos los campos son obligatorios",
		})
		return
	}

	var exists int
	err := a.db.QueryRow("SELECT 1 FROM usuarios WHERE correo = ?", correo).Scan(&exists)
	if err == nil {
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Este correo ya está registrado",
		})
		return
	}
	if err != sql.ErrNoRows {
		log.Printf("Error al verificar existencia de correo %q: %v", correo, err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error interno al verificar el correo",
		})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Error al hashear contraseña para registro: %v", err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error interno al crear la cuenta",
		})
		return
	}

	_, err = a.db.Exec(`
		INSERT INTO usuarios (nombre, correo, password, cookie)
		VALUES (?, ?, ?, ?)`,
		nombre, correo, hashedPassword, "",
	)
	if err != nil {
		log.Printf("Error al insertar nuevo usuario (correo %q): %v", correo, err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error al crear la cuenta. Intente con otro correo.",
		})
		return
	}

	a.renderHTML(ctx, "login.html", map[string]string{
		"Success": "¡Cuenta creada con éxito! Ahora inicia sesión.",
	})
}
func (a *App) procesarLogin(ctx *fasthttp.RequestCtx) {
	correo := strings.TrimSpace(string(ctx.PostArgs().Peek("username")))
	password := strings.TrimSpace(string(ctx.PostArgs().Peek("password")))

	if correo == "" || password == "" {
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Correo y contraseña son obligatorios",
		})
		return
	}

	var dbID int
	var dbHashedPass string
	err := a.db.QueryRow(`
		SELECT id_usr, password 
		FROM usuarios 
		WHERE correo = ?`,
		correo,
	).Scan(&dbID, &dbHashedPass)

	if err != nil {
		if err == sql.ErrNoRows {
			a.renderHTML(ctx, "login.html", map[string]string{
				"Error": "Correo o contraseña incorrectos",
			})
			return
		}
		log.Printf("Error en consulta de login para correo %q: %v", correo, err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error interno del servidor",
		})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(dbHashedPass), []byte(password)); err != nil {
		log.Printf("Intento de login fallido para correo %q: contraseña incorrecta", correo)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Correo o contraseña incorrectos",
		})
		return
	}

	llave, err := generarCookieSegura(32)
	if err != nil {
		log.Printf("Error generando token seguro para login userID %d: %v", dbID, err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error interno del servidor",
		})
		return
	}

	cookieID := fasthttp.AcquireCookie()
	cookieID.SetKey("id_usr")
	cookieID.SetValue(strconv.Itoa(dbID))
	cookieID.SetExpire(time.Now().Add(24 * time.Hour))
	cookieID.SetPath("/")
	cookieID.SetHTTPOnly(true)
	cookieID.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	ctx.Response.Header.SetCookie(cookieID)
	fasthttp.ReleaseCookie(cookieID)

	cookieKey := fasthttp.AcquireCookie()
	cookieKey.SetKey("key")
	cookieKey.SetValue(llave)
	cookieKey.SetExpire(time.Now().Add(24 * time.Hour))
	cookieKey.SetPath("/")
	cookieKey.SetHTTPOnly(true)
	cookieKey.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	ctx.Response.Header.SetCookie(cookieKey)
	fasthttp.ReleaseCookie(cookieKey)

	_, err = a.db.Exec("UPDATE usuarios SET cookie = ? WHERE id_usr = ?", llave, dbID)
	if err != nil {
		log.Printf("Error al guardar token en BD para userID %d: %v", dbID, err)
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Error interno del servidor. Intenta nuevamente.",
		})
		return
	}

	log.Printf("Login exitoso - Usuario %d (%s) autenticado correctamente", dbID, correo)

	ctx.Redirect("/menu", fasthttp.StatusFound)
}
func generarCookieSegura(longitud int) (string, error) {
	if longitud <= 0 {
		return "", fmt.Errorf("longitud debe ser mayor que 0, recibida: %d", longitud)
	}

	bytes := make([]byte, longitud)
	_, err := rand.Read(bytes)
	if err != nil {
		return "", fmt.Errorf("fallo al generar bytes aleatorios seguros: %w", err)
	}

	const alfabeto = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	const lenAlfabeto = len(alfabeto)

	var sb strings.Builder
	sb.Grow(longitud)

	for _, b := range bytes {
		sb.WriteByte(alfabeto[b%byte(lenAlfabeto)])
	}

	return sb.String(), nil
}
func (a *App) logout(ctx *fasthttp.RequestCtx) {
	cookieID := fasthttp.AcquireCookie()
	cookieID.SetKey("id_usr")
	cookieID.SetValue("")
	cookieID.SetPath("/")
	cookieID.SetHTTPOnly(true)

	cookieID.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	cookieID.SetExpire(time.Unix(0, 0))
	ctx.Response.Header.SetCookie(cookieID)
	fasthttp.ReleaseCookie(cookieID)

	cookieKey := fasthttp.AcquireCookie()
	cookieKey.SetKey("key")
	cookieKey.SetValue("")
	cookieKey.SetPath("/")
	cookieKey.SetHTTPOnly(true)

	cookieKey.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	cookieKey.SetExpire(time.Unix(0, 0))
	ctx.Response.Header.SetCookie(cookieKey)
	fasthttp.ReleaseCookie(cookieKey)

	log.Printf("Logout exitoso - sesión cerrada")
	a.redirect(ctx, "/")
}

// ====================== MENÚ ======================

func (a *App) mostrarMenu(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	log.Printf("Usuario %d accediendo al menú principal", userID)

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	} else {
		mensaje = ""
	}

	data := map[string]any{
		"UserID":  userID,
		"Mensaje": mensaje,
	}

	a.renderHTML(ctx, "menu.html", data)
}

// ====================== SUPERMERCADOS ======================

func (a *App) mostrarCrearSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	log.Printf("Usuario %d accediendo a formulario de creación de supermercado", userID)

	a.renderHTML(ctx, "crear-super.html", nil)
}
func (a *App) crearSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	direccion := strings.TrimSpace(string(ctx.PostArgs().Peek("direccion")))

	if nombre == "" || direccion == "" {
		log.Printf("Intento de crear supermercado inválido por userID %d: campos vacíos", userID)
		a.redirect(ctx, "/menu?mensaje=El+nombre+y+la+dirección+son+obligatorios")
		return
	}

	res, err := a.db.Exec(`
		INSERT INTO supermercados (nombre, direccion)
		VALUES (?, ?)`,
		nombre, direccion,
	)
	if err != nil {
		log.Printf("Error al crear supermercado para userID %d: %v (nombre: %q)", userID, err, nombre)
		a.redirect(ctx, "/menu?mensaje=Error+al+crear+supermercado")
		return
	}

	idSup64, err := res.LastInsertId()
	if err != nil {
		log.Printf("Error al obtener LastInsertId después de crear supermercado (userID %d): %v", userID, err)
		a.redirect(ctx, "/menu?mensaje=Error+al+obtener+ID+del+supermercado")
		return
	}
	idSup := int(idSup64)

	_, err = a.db.Exec(`
		INSERT INTO permisos (id_usr, id_sup)
		VALUES (?, ?)`,
		userID, idSup,
	)
	if err != nil {
		log.Printf("Error al asignar permiso al userID %d para supermercado %d: %v", userID, idSup, err)
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Supermercado <strong>%s</strong> creado correctamente", nombreEsc)

	log.Printf("Supermercado creado exitosamente - ID %d, nombre: %s, userID: %d", idSup, nombre, userID)

	a.redirect(ctx, "/menu?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) listarSupermercados(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a listarSupermercados")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre, s.direccion
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al listar supermercados para userID %d: %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		a.renderHTML(ctx, "listar-super.html", map[string]any{
			"Error":   "No se pudieron cargar los supermercados. Intenta más tarde.",
			"Mensaje": template.HTML(""),
			"UserID":  userID,
		})
		return
	}
	defer rows.Close()

	type Supermercado struct {
		ID        int    `json:"id,omitempty"`
		Nombre    string `json:"nombre"`
		Direccion string `json:"direccion"`
	}

	var supermercados []Supermercado

	for rows.Next() {
		var s Supermercado
		if err := rows.Scan(&s.ID, &s.Nombre, &s.Direccion); err != nil {
			log.Printf("Error al escanear fila en listarSupermercados (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, s)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en listarSupermercados (userID %d): %v", userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Supermercados": supermercados,
		"Mensaje":       mensaje,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó %d supermercados", userID, len(supermercados))

	a.renderHTML(ctx, "listar-super.html", data)
}
func (a *App) mostrarapiSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		ctx.SetBodyString(`{"error": "No autenticado"}`)
		return
	}

	rows, err := a.db.Query(`
		SELECT Id_sup, nombre, direccion 
		FROM supermercados 
		WHERE id_user = ? 
		ORDER BY nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error en mostrarapiSupermercado - query fallida (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al cargar supermercados"}`)
		return
	}
	defer rows.Close()

	type Supermercado struct {
		ID        int    `json:"id"`
		Nombre    string `json:"nombre"`
		Direccion string `json:"direccion"`
	}

	var supermercados []Supermercado

	for rows.Next() {
		var s Supermercado
		if err := rows.Scan(&s.ID, &s.Nombre, &s.Direccion); err != nil {
			log.Printf("Error al escanear fila en mostrarapiSupermercado (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, s)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en mostrarapiSupermercado (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error al procesar los datos"}`)
		return
	}

	log.Printf("API /api/supermercado - userID %d devolvió %d supermercados", userID, len(supermercados))

	ctx.SetContentType("application/json; charset=utf-8")
	jsonData, err := json.Marshal(supermercados)
	if err != nil {
		log.Printf("Error al marshal JSON en mostrarapiSupermercado (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al generar respuesta"}`)
		return
	}

	ctx.SetBody(jsonData)
}
func (a *App) mostrarEditarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a editar supermercado")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID inválido en mostrarEditarSupermercado: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	var nombre, direccion string
	err = a.db.QueryRow(`
		SELECT s.nombre, s.direccion
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE s.Id_sup = ? AND p.id_usr = ?`,
		id, userID,
	).Scan(&nombre, &direccion)

	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("Supermercado no encontrado o sin permiso - ID %d, userID %d", id, userID)
			a.redirect(ctx, "/listar-super?mensaje=Supermercado+no+encontrado+o+sin+permiso")
			return
		}
		log.Printf("Error al cargar supermercado para edición - ID %d, userID %d: %v", id, userID, err)
		a.redirect(ctx, "/listar-super?mensaje=Error+al+cargar+datos+del+supermercado")
		return
	}

	data := map[string]any{
		"Supermercado": map[string]any{
			"ID":        id,
			"Nombre":    nombre,
			"Direccion": direccion,
		},
		"UserID": userID,
	}

	log.Printf("Usuario %d cargó formulario de edición para supermercado ID %d (%s)", userID, id, nombre)

	a.renderHTML(ctx, "editar-super.html", data)
}
func (a *App) actualizarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de actualización no autenticado en supermercado")
		a.redirect(ctx, "/")
		return
	}

	idStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id")))
	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	direccion := strings.TrimSpace(string(ctx.PostArgs().Peek("direccion")))

	if idStr == "" || nombre == "" || direccion == "" {
		log.Printf("Actualización inválida - campos vacíos (userID %d)", userID)
		a.redirect(ctx, "/listar-super?mensaje=ID%2C+nombre+y+dirección+son+obligatorios")
		return
	}

	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID inválido en actualización: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	result, err := a.db.Exec(`
		UPDATE supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		SET s.nombre = ?, s.direccion = ?
		WHERE s.Id_sup = ? AND p.id_usr = ?`,
		nombre, direccion, id, userID,
	)
	if err != nil {
		log.Printf("Error al actualizar supermercado ID %d para userID %d: %v (nombre: %q)", id, userID, err, nombre)
		a.redirect(ctx, "/listar-super?mensaje=Error+al+actualizar+o+sin+permiso")
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		log.Printf("Actualización sin efecto - ID %d no encontrado o sin permiso (userID %d)", id, userID)
		a.redirect(ctx, "/listar-super?mensaje=Supermercado+no+encontrado+o+sin+permiso")
		return
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Supermercado <strong>%s</strong> actualizado correctamente", nombreEsc)

	log.Printf("Supermercado actualizado exitosamente - ID %d, nombre: %s, userID: %d", id, nombre, userID)

	a.redirect(ctx, "/listar-super?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) eliminarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de eliminación no autenticado en supermercado")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID inválido en eliminación: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		log.Printf("Error al iniciar transacción para eliminar supermercado ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-super?mensaje=Error+interno+al+eliminar")
		return
	}
	defer tx.Rollback()

	result, err := tx.Exec(`
		DELETE s FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE s.Id_sup = ? AND p.id_usr = ?`,
		id, userID,
	)
	if err != nil {
		log.Printf("Error al eliminar supermercado ID %d para userID %d: %v", id, userID, err)
		a.redirect(ctx, "/listar-super?mensaje=Error+al+eliminar+o+sin+permiso")
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		log.Printf("Eliminación sin efecto - ID %d no encontrado o sin permiso (userID %d)", id, userID)
		a.redirect(ctx, "/listar-super?mensaje=Supermercado+no+encontrado+o+sin+permiso")
		return
	}

	if err := tx.Commit(); err != nil {
		log.Printf("Error al commit transacción eliminación supermercado ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-super?mensaje=Error+final+al+eliminar")
		return
	}

	log.Printf("Supermercado eliminado exitosamente - ID %d, userID %d", id, userID)

	a.redirect(ctx, "/listar-super?mensaje=Supermercado+eliminado+correctamente")
}

// ====================== CATEGORÍAS ======================

func (a *App) mostrarCrearCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a crear categoría")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para crear categoría (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		a.renderHTML(ctx, "crear-categoria.html", map[string]any{
			"Error": "No se pudieron cargar los supermercados. Intenta más tarde.",
		})
		return
	}
	defer rows.Close()

	var supermercados []map[string]any

	for rows.Next() {
		var id int
		var nombre string
		if err := rows.Scan(&id, &nombre); err != nil {
			log.Printf("Error al escanear fila en mostrarCrearCategoria (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, map[string]any{
			"ID":     id,
			"Nombre": nombre,
		})
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en mostrarCrearCategoria (userID %d): %v", userID, err)
	}

	data := map[string]any{
		"Supermercados": supermercados,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó formulario para crear categoría - %d supermercados disponibles", userID, len(supermercados))

	a.renderHTML(ctx, "crear-categoria.html", data)
}
func (a *App) apiCategoriasPorSuper(ctx *fasthttp.RequestCtx) {
	ctx.SetContentType("application/json; charset=utf-8")

	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetBodyString("[]")
		return
	}

	idSupStr := ctx.UserValue("id").(string)
	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		log.Printf("API apiCategoriasPorSuper - ID inválido: %q (userID %d)", idSupStr, userID)
		ctx.SetBodyString("[]")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*) 
		FROM permisos 
		WHERE id_usr = ? AND id_sup = ?`,
		userID, idSup,
	).Scan(&count)

	if err != nil || count == 0 {
		log.Printf("API apiCategoriasPorSuper - sin permiso o error (supermercado %d, userID %d): %v", idSup, userID, err)
		ctx.SetBodyString("[]")
		return
	}

	rows, err := a.db.Query(`
		SELECT id_cat, nombre
		FROM categorias
		WHERE id_sup = ?
		ORDER BY nombre ASC`,
		idSup,
	)
	if err != nil {
		log.Printf("Error en apiCategoriasPorSuper - query fallida (supermercado %d, userID %d): %v", idSup, userID, err)
		ctx.SetBodyString("[]")
		return
	}
	defer rows.Close()

	type Categoria struct {
		ID     int    `json:"id"`
		Nombre string `json:"nombre"`
	}

	var categorias []Categoria

	for rows.Next() {
		var c Categoria
		if err := rows.Scan(&c.ID, &c.Nombre); err != nil {
			log.Printf("Error al escanear fila en apiCategoriasPorSuper (supermercado %d): %v", idSup, err)
			continue
		}
		categorias = append(categorias, c)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en apiCategoriasPorSuper (supermercado %d, userID %d): %v", idSup, userID, err)
		ctx.SetBodyString("[]")
		return
	}

	log.Printf("API apiCategoriasPorSuper - userID %d, supermercado %d: %d categorías devueltas", userID, idSup, len(categorias))

	jsonData, err := json.Marshal(categorias)
	if err != nil {
		log.Printf("Error al marshal JSON en apiCategoriasPorSuper (supermercado %d): %v", idSup, err)
		ctx.SetBodyString("[]")
		return
	}

	ctx.SetBody(jsonData)
}
func (a *App) apiCategorias(ctx *fasthttp.RequestCtx) {
	ctx.SetContentType("application/json; charset=utf-8")

	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetBodyString("[]")
		return
	}

	rows, err := a.db.Query(`
		SELECT c.id_cat, c.nombre
		FROM categorias c
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY c.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error en apiCategorias - query fallida (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al cargar categorías"}`)
		return
	}
	defer rows.Close()

	type Categoria struct {
		ID     int    `json:"id"`
		Nombre string `json:"nombre"`
	}

	var categorias []Categoria

	for rows.Next() {
		var c Categoria
		if err := rows.Scan(&c.ID, &c.Nombre); err != nil {
			log.Printf("Error al escanear fila en apiCategorias (userID %d): %v", userID, err)
			continue
		}
		categorias = append(categorias, c)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en apiCategorias (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error al procesar los datos"}`)
		return
	}

	log.Printf("API /api/categorias - userID %d devolvió %d categorías", userID, len(categorias))

	jsonData, err := json.Marshal(categorias)
	if err != nil {
		log.Printf("Error al marshal JSON en apiCategorias (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al generar respuesta"}`)
		return
	}

	ctx.SetBody(jsonData)
}
func (a *App) crearCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de creación de categoría no autenticado")
		a.redirect(ctx, "/")
		return
	}

	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	idSupStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_sup")))

	if nombre == "" {
		log.Printf("Creación de categoría inválida - nombre vacío (userID %d)", userID)
		a.redirect(ctx, "/menu?mensaje=El+nombre+es+obligatorio")
		return
	}

	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		log.Printf("ID supermercado inválido en creación de categoría: %q (userID %d)", idSupStr, userID)
		a.redirect(ctx, "/menu?mensaje=Supermercado+inválido")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*) 
		FROM permisos 
		WHERE id_usr = ? AND id_sup = ?`,
		userID, idSup,
	).Scan(&count)

	if err != nil || count == 0 {
		log.Printf("Sin permiso para crear categoría en supermercado %d (userID %d): %v", idSup, userID, err)
		a.redirect(ctx, "/menu?mensaje=No+tienes+permiso+para+este+supermercado")
		return
	}

	_, err = a.db.Exec(`
		INSERT INTO categorias (nombre, id_sup)
		VALUES (?, ?)`,
		nombre, idSup,
	)
	if err != nil {
		log.Printf("Error al crear categoría en supermercado %d (userID %d): %v (nombre: %q)", idSup, userID, err, nombre)
		a.redirect(ctx, "/menu?mensaje=Error+al+crear+categoría")
		return
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Categoría <strong>%s</strong> creada correctamente", nombreEsc)

	log.Printf("Categoría creada exitosamente - nombre: %s, supermercado ID %d, userID %d", nombre, idSup, userID)

	a.redirect(ctx, "/menu?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) seleccionarSupermercadoParaCategorias(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a seleccionar supermercado para categorías")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre, s.direccion
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para selección de categorías (userID %d): %v", userID, err)
		a.renderHTML(ctx, "seleccionar-super-categorias.html", map[string]any{
			"Error":   "No se pudieron cargar los supermercados. Intenta más tarde.",
			"Mensaje": template.HTML(""),
			"UserID":  userID,
		})
		return
	}
	defer rows.Close()

	type Supermercado struct {
		ID        int    `json:"id,omitempty"`
		Nombre    string `json:"nombre"`
		Direccion string `json:"direccion"`
	}

	var supermercados []Supermercado

	for rows.Next() {
		var s Supermercado
		if err := rows.Scan(&s.ID, &s.Nombre, &s.Direccion); err != nil {
			log.Printf("Error al escanear fila en seleccionarSupermercadoParaCategorias (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, s)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en seleccionarSupermercadoParaCategorias (userID %d): %v", userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Supermercados": supermercados,
		"Mensaje":       mensaje,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó selector de supermercado para categorías - %d opciones disponibles", userID, len(supermercados))

	a.renderHTML(ctx, "seleccionar-super-categorias.html", data)
}
func (a *App) listarCategoriasPorSuper(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a listar categorías por supermercado")
		a.redirect(ctx, "/")
		return
	}

	idSupStr := ctx.UserValue("id").(string)
	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		log.Printf("ID supermercado inválido en listarCategoriasPorSuper: %q (userID %d)", idSupStr, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=Supermercado+inválido")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*) 
		FROM permisos 
		WHERE id_usr = ? AND id_sup = ?`,
		userID, idSup,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso en listarCategoriasPorSuper (supermercado %d, userID %d): %v", idSup, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+verificar+permiso")
		return
	}
	if count == 0 {
		log.Printf("Sin permiso para ver categorías del supermercado %d (userID %d)", idSup, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=Sin+permiso")
		return
	}

	var superNombre string
	err = a.db.QueryRow(`
		SELECT nombre 
		FROM supermercados 
		WHERE Id_sup = ?`,
		idSup,
	).Scan(&superNombre)
	if err != nil {
		log.Printf("Error al cargar nombre del supermercado %d para userID %d: %v", idSup, userID, err)
		superNombre = "Supermercado desconocido"
	}

	rows, err := a.db.Query(`
		SELECT id_cat, nombre
		FROM categorias
		WHERE id_sup = ?
		ORDER BY nombre ASC`,
		idSup,
	)
	if err != nil {
		log.Printf("Error al cargar categorías del supermercado %d (userID %d): %v", idSup, userID, err)
		a.renderHTML(ctx, "listar-categorias-super.html", map[string]any{
			"SupermercadoNombre": superNombre,
			"SupermercadoID":     idSup,
			"Error":              "No se pudieron cargar las categorías. Intenta más tarde.",
			"Mensaje":            template.HTML(""),
		})
		return
	}
	defer rows.Close()

	type Categoria struct {
		ID     int    `json:"id,omitempty"`
		Nombre string `json:"nombre"`
	}

	var categorias []Categoria

	for rows.Next() {
		var c Categoria
		if err := rows.Scan(&c.ID, &c.Nombre); err != nil {
			log.Printf("Error al escanear fila en listarCategoriasPorSuper (supermercado %d): %v", idSup, err)
			continue
		}
		categorias = append(categorias, c)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en listarCategoriasPorSuper (supermercado %d, userID %d): %v", idSup, userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Categorias":         categorias,
		"SupermercadoNombre": superNombre,
		"SupermercadoID":     idSup,
		"Mensaje":            mensaje,
		"UserID":             userID,
		"Count":              len(categorias),
	}

	log.Printf("Usuario %d cargó lista de categorías para supermercado %d - %d categorías encontradas", userID, idSup, len(categorias))

	a.renderHTML(ctx, "listar-categorias-super.html", data)
}
func (a *App) mostrarEditarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a editar categoría")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID categoría inválido en mostrarEditarCategoria: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=Categoría+inválida")
		return
	}

	var nombre string
	var idSup int
	err = a.db.QueryRow(`
		SELECT c.nombre, c.id_sup
		FROM categorias c
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?`,
		id, userID,
	).Scan(&nombre, &idSup)

	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("Categoría no encontrada o sin permiso - ID %d, userID %d", id, userID)
			a.redirect(ctx, "/listar-categorias?mensaje=Categoría+no+encontrada+o+sin+permiso")
			return
		}
		log.Printf("Error al cargar categoría para edición - ID %d, userID %d: %v", id, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+cargar+datos+de+la+categoría")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre
		FROM supermercados s
		INNER JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para edición de categoría %d (userID %d): %v", id, userID, err)
		a.renderHTML(ctx, "editar-categoria.html", map[string]any{
			"Error": "No se pudieron cargar los supermercados disponibles.",
			"Categoria": map[string]any{
				"ID":     id,
				"Nombre": nombre,
			},
		})
		return
	}
	defer rows.Close()

	var supermercados []map[string]any
	for rows.Next() {
		var sID int
		var sNombre string
		if err := rows.Scan(&sID, &sNombre); err != nil {
			log.Printf("Error al escanear supermercado en mostrarEditarCategoria: %v", err)
			continue
		}
		supermercados = append(supermercados, map[string]any{
			"ID":       sID,
			"Nombre":   sNombre,
			"Selected": sID == idSup,
		})
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar supermercados en mostrarEditarCategoria (userID %d): %v", userID, err)
	}

	data := map[string]any{
		"Categoria": map[string]any{
			"ID":     id,
			"Nombre": nombre,
		},
		"Supermercados": supermercados,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó formulario de edición para categoría ID %d (%s) - %d supermercados disponibles", userID, id, nombre, len(supermercados))

	a.renderHTML(ctx, "editar-categoria.html", data)
}
func (a *App) actualizarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de actualización de categoría no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id")))
	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	idSupStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_sup")))

	if idStr == "" || nombre == "" || idSupStr == "" {
		log.Printf("Actualización de categoría inválida - campos vacíos (userID %d)", userID)
		a.redirect(ctx, "/listar-categorias?mensaje=ID%2C+nombre+y+supermercado+son+obligatorios")
		return
	}

	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID categoría inválido en actualización: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=ID+inválido")
		return
	}

	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		log.Printf("ID supermercado inválido en actualización de categoría: %q (userID %d)", idSupStr, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=Supermercado+inválido")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM categorias c
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?`,
		id, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso original en actualizarCategoria (cat ID %d, userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+verificar+permiso")
		return
	}
	if count == 0 {
		log.Printf("Sin permiso o categoría no encontrada al actualizar - ID %d (userID %d)", id, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=Sin+permiso+o+categoría+no+encontrada")
		return
	}

	err = a.db.QueryRow(`
		SELECT COUNT(*) 
		FROM permisos 
		WHERE id_usr = ? AND id_sup = ?`,
		userID, idSup,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar nuevo supermercado en actualizarCategoria (sup ID %d, userID %d): %v", idSup, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+verificar+nuevo+supermercado")
		return
	}
	if count == 0 {
		log.Printf("Sin permiso para el nuevo supermercado %d al actualizar categoría %d (userID %d)", idSup, id, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=No+tienes+permiso+para+ese+supermercado")
		return
	}

	_, err = a.db.Exec(`
		UPDATE categorias 
		SET nombre = ?, id_sup = ? 
		WHERE id_cat = ?`,
		nombre, idSup, id,
	)
	if err != nil {
		log.Printf("Error al actualizar categoría ID %d (nuevo sup %d, userID %d): %v (nombre: %q)", id, idSup, userID, err, nombre)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+guardar+la+categoría")
		return
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Categoría <strong>%s</strong> actualizada correctamente", nombreEsc)

	log.Printf("Categoría actualizada exitosamente - ID %d, nuevo nombre: %s, nuevo sup: %d, userID %d", id, nombre, idSup, userID)

	a.redirect(ctx, "/listar-categorias?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) eliminarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de eliminación de categoría no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID categoría inválido en eliminación: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=ID+inválido")
		return
	}

	var count int
	checkQuery := `
		SELECT COUNT(*)
		FROM categorias c
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?
	`
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para eliminar categoría ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso o categoría no encontrada al eliminar - ID %d (userID %d)", id, userID)
		a.redirect(ctx, "/listar-categorias?mensaje=No+tienes+permiso+o+categoría+no+encontrada")
		return
	}

	_, err = a.db.Exec("DELETE FROM categorias WHERE id_cat = ?", id)
	if err != nil {
		log.Printf("Error al eliminar categoría ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+eliminar+la+categoría")
		return
	}

	log.Printf("Categoría eliminada exitosamente - ID %d, userID %d", id, userID)

	a.redirect(ctx, "/listar-categorias?mensaje=Categoría+eliminada+correctamente")
}
func (a *App) apiProductosPorCategoria(ctx *fasthttp.RequestCtx) {
	ctx.SetContentType("application/json; charset=utf-8")

	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetBodyString("[]")
		return
	}

	idCatStr := ctx.UserValue("id").(string)
	idCat, err := strconv.Atoi(idCatStr)
	if err != nil || idCat <= 0 {
		log.Printf("API apiProductosPorCategoria - ID categoría inválido: %q (userID %d)", idCatStr, userID)
		ctx.SetBodyString("[]")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM categorias c
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?`,
		idCat, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso en apiProductosPorCategoria (cat %d, userID %d): %v", idCat, userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al verificar permiso"}`)
		return
	}

	if count == 0 {
		log.Printf("Sin permiso para ver productos de categoría %d (userID %d)", idCat, userID)
		ctx.SetBodyString("[]")
		return
	}

	rows, err := a.db.Query(`
		SELECT p.id_pro, p.nombre, MIN(v.precio) AS precio
		FROM productos p
		LEFT JOIN variantes v ON p.id_pro = v.id_pro
		WHERE p.id_cat = ?
		GROUP BY p.id_pro
		ORDER BY p.nombre ASC`,
		idCat,
	)
	if err != nil {
		log.Printf("Error en apiProductosPorCategoria - query fallida (cat %d, userID %d): %v", idCat, userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al cargar productos"}`)
		return
	}
	defer rows.Close()

	type Producto struct {
		ID     int             `json:"id"`
		Nombre string          `json:"nombre"`
		Precio sql.NullFloat64 `json:"precio"`
	}

	var productos []Producto

	for rows.Next() {
		var p Producto
		if err := rows.Scan(&p.ID, &p.Nombre, &p.Precio); err != nil {
			log.Printf("Error al escanear fila en apiProductosPorCategoria (cat %d): %v", idCat, err)
			continue
		}
		productos = append(productos, p)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en apiProductosPorCategoria (cat %d, userID %d): %v", idCat, userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error al procesar los datos"}`)
		return
	}

	log.Printf("API /api/productos-categoria/%d - userID %d devolvió %d productos", idCat, userID, len(productos))

	jsonData, err := json.Marshal(productos)
	if err != nil {
		log.Printf("Error al marshal JSON en apiProductosPorCategoria (cat %d): %v", idCat, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`{"error": "Error interno al generar respuesta"}`)
		return
	}

	ctx.SetBody(jsonData)
}

// ====================== PRODUCTOS ======================

func (a *App) mostrarCrearProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a crear producto")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para crear producto (userID %d): %v", userID, err)
		a.renderHTML(ctx, "crear-producto.html", map[string]any{
			"Error":  "No se pudieron cargar los supermercados disponibles. Intenta más tarde.",
			"UserID": userID,
		})
		return
	}
	defer rows.Close()

	var supermercados []map[string]any

	for rows.Next() {
		var id int
		var nombre string
		if err := rows.Scan(&id, &nombre); err != nil {
			log.Printf("Error al escanear supermercado en mostrarCrearProducto (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, map[string]any{
			"ID":     id,
			"Nombre": nombre,
		})
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en mostrarCrearProducto (userID %d): %v", userID, err)
	}

	data := map[string]any{
		"Supermercados": supermercados,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó formulario para crear producto - %d supermercados disponibles", userID, len(supermercados))

	a.renderHTML(ctx, "crear-producto.html", data)
}
func (a *App) crearProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de creación de producto no autenticado")
		a.redirect(ctx, "/")
		return
	}

	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	idCatStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_cat")))

	if nombre == "" || idCatStr == "" {
		log.Printf("Creación de producto inválida - campos vacíos (userID %d)", userID)
		a.redirect(ctx, "/menu?mensaje=Complete+todos+los+campos")
		return
	}

	idCat, err := strconv.Atoi(idCatStr)
	if err != nil || idCat <= 0 {
		log.Printf("ID categoría inválido en creación de producto: %q (userID %d)", idCatStr, userID)
		a.redirect(ctx, "/menu?mensaje=Categoría+inválida")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM categorias c
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?`,
		idCat, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para crear producto en categoría %d (userID %d): %v", idCat, userID, err)
		a.redirect(ctx, "/menu?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso para crear producto en categoría %d (userID %d)", idCat, userID)
		a.redirect(ctx, "/menu?mensaje=Sin+permiso+para+esta+categoría")
		return
	}

	_, err = a.db.Exec(`
		INSERT INTO productos (nombre, id_cat)
		VALUES (?, ?)`,
		nombre, idCat,
	)
	if err != nil {
		log.Printf("Error al crear producto en categoría %d (userID %d): %v (nombre: %q)", idCat, userID, err, nombre)
		a.redirect(ctx, "/menu?mensaje=Error+al+guardar+el+producto")
		return
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Producto <strong>%s</strong> agregado con éxito", nombreEsc)

	log.Printf("Producto creado exitosamente - nombre: %s, categoría ID %d, userID %d", nombre, idCat, userID)

	a.redirect(ctx, "/menu?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) listarProductos(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a listar productos")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT p.id_pro, p.nombre, c.nombre AS cat_nombre, s.nombre AS super_nombre
		FROM productos p
		INNER JOIN categorias c ON p.id_cat = c.id_cat
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE per.id_usr = ?
		ORDER BY s.nombre ASC, c.nombre ASC, p.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar productos para userID %d: %v", userID, err)
		a.renderHTML(ctx, "listar-productos.html", map[string]any{
			"Productos": []map[string]any{},
			"Error":     "No se pudieron cargar los productos. Intenta más tarde.",
			"Mensaje":   template.HTML(""),
			"UserID":    userID,
		})
		return
	}
	defer rows.Close()

	type Variante struct {
		ID     int             `json:"id,omitempty"`
		Nombre string          `json:"nombre"`
		Precio sql.NullFloat64 `json:"precio"`
	}

	type Producto struct {
		ID              int        `json:"id"`
		Nombre          string     `json:"nombre"`
		CategoriaNombre string     `json:"categoria_nombre"`
		SuperNombre     string     `json:"super_nombre"`
		Variantes       []Variante `json:"variantes"`
	}

	var productos []Producto

	for rows.Next() {
		var prod Producto
		if err := rows.Scan(&prod.ID, &prod.Nombre, &prod.CategoriaNombre, &prod.SuperNombre); err != nil {
			log.Printf("Error al escanear fila en listarProductos (userID %d): %v", userID, err)
			continue
		}

		varRows, err := a.db.Query(`
			SELECT id_var, nombre, precio
			FROM variantes
			WHERE id_pro = ?
			ORDER BY nombre ASC`,
			prod.ID,
		)
		if err != nil {
			log.Printf("Error al cargar variantes para producto %d (userID %d): %v", prod.ID, userID, err)
		} else {
			defer varRows.Close()
			for varRows.Next() {
				var v Variante
				if err := varRows.Scan(&v.ID, &v.Nombre, &v.Precio); err != nil {
					log.Printf("Error al escanear variante para producto %d: %v", prod.ID, err)
					continue
				}
				prod.Variantes = append(prod.Variantes, v)
			}
			if err := varRows.Err(); err != nil {
				log.Printf("Error al iterar variantes para producto %d: %v", prod.ID, err)
			}
		}

		productos = append(productos, prod)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en listarProductos (userID %d): %v", userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Productos": productos,
		"Mensaje":   mensaje,
		"UserID":    userID,
		"Count":     len(productos),
	}

	log.Printf("Usuario %d cargó lista de productos - %d productos encontrados", userID, len(productos))

	a.renderHTML(ctx, "listar-productos.html", data)
}
func (a *App) mostrarEditarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a editar producto")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID producto inválido en mostrarEditarProducto: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Producto+inválido")
		return
	}

	var nombre string
	var idCat int
	err = a.db.QueryRow(`
		SELECT p.nombre, p.id_cat
		FROM productos p
		INNER JOIN categorias c ON p.id_cat = c.id_cat
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE p.id_pro = ? AND per.id_usr = ?`,
		id, userID,
	).Scan(&nombre, &idCat)

	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("Producto no encontrado o sin permiso - ID %d, userID %d", id, userID)
			a.redirect(ctx, "/listar-productos?mensaje=Producto+no+encontrado+o+sin+permiso")
			return
		}
		log.Printf("Error al cargar producto para edición - ID %d, userID %d: %v", id, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+cargar+datos+del+producto")
		return
	}

	rows, err := a.db.Query(`
		SELECT c.id_cat, c.nombre
		FROM categorias c
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE per.id_usr = ?
		ORDER BY c.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar categorías para edición de producto %d (userID %d): %v", id, userID, err)
		a.renderHTML(ctx, "editar-producto.html", map[string]any{
			"Error": "No se pudieron cargar las categorías disponibles.",
			"Producto": map[string]any{
				"ID":     id,
				"Nombre": nombre,
			},
		})
		return
	}
	defer rows.Close()

	var categorias []map[string]any
	for rows.Next() {
		var catID int
		var catNombre string
		if err := rows.Scan(&catID, &catNombre); err != nil {
			log.Printf("Error al escanear categoría en mostrarEditarProducto: %v", err)
			continue
		}
		categorias = append(categorias, map[string]any{
			"ID":       catID,
			"Nombre":   catNombre,
			"Selected": catID == idCat,
		})
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar categorías en mostrarEditarProducto (userID %d): %v", userID, err)
	}

	data := map[string]any{
		"Producto": map[string]any{
			"ID":     id,
			"Nombre": nombre,
		},
		"Categorias": categorias,
		"UserID":     userID,
		"Count":      len(categorias),
	}

	log.Printf("Usuario %d cargó formulario de edición para producto ID %d (%s) - %d categorías disponibles", userID, id, nombre, len(categorias))

	a.renderHTML(ctx, "editar-producto.html", data)
}
func (a *App) actualizarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de actualización de producto no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id")))
	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	idCatStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_cat")))

	if idStr == "" || nombre == "" || idCatStr == "" {
		log.Printf("Actualización de producto inválida - campos vacíos (userID %d)", userID)
		a.redirect(ctx, "/listar-productos?mensaje=ID%2C+nombre+y+categoría+son+obligatorios")
		return
	}

	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID producto inválido en actualización: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=ID+inválido")
		return
	}

	idCat, err := strconv.Atoi(idCatStr)
	if err != nil || idCat <= 0 {
		log.Printf("ID categoría inválido en actualización de producto: %q (userID %d)", idCatStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Categoría+inválida")
		return
	}

	var count int
	checkQuery := `
		SELECT COUNT(*)
		FROM productos p
		INNER JOIN categorias c ON p.id_cat = c.id_cat
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE p.id_pro = ? AND per.id_usr = ?
	`
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso original en actualizarProducto (prod ID %d, userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso o producto no encontrado al actualizar - ID %d (userID %d)", id, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+producto+no+encontrado")
		return
	}

	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM categorias c
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE c.id_cat = ? AND per.id_usr = ?`,
		idCat, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar nueva categoría en actualizarProducto (cat ID %d, userID %d): %v", idCat, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+nueva+categoría")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso para la nueva categoría %d al actualizar producto %d (userID %d)", idCat, id, userID)
		a.redirect(ctx, "/listar-productos?mensaje=No+tienes+permiso+para+esa+categoría")
		return
	}

	_, err = a.db.Exec(`
		UPDATE productos 
		SET nombre = ?, id_cat = ? 
		WHERE id_pro = ?`,
		nombre, idCat, id,
	)
	if err != nil {
		log.Printf("Error al actualizar producto ID %d (nueva cat %d, userID %d): %v (nombre: %q)", id, idCat, userID, err, nombre)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+guardar+el+producto")
		return
	}

	nombreEsc := template.HTMLEscapeString(nombre)
	mensaje := fmt.Sprintf("Producto <strong>%s</strong> actualizado correctamente", nombreEsc)

	log.Printf("Producto actualizado exitosamente - ID %d, nuevo nombre: %s, nueva cat: %d, userID %d", id, nombre, idCat, userID)

	a.redirect(ctx, "/listar-productos?mensaje="+url.QueryEscape(mensaje))
}
func (a *App) eliminarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de eliminación de producto no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		log.Printf("ID producto inválido en eliminación: %q (userID %d)", idStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=ID+inválido")
		return
	}

	var count int
	checkQuery := `
		SELECT COUNT(*)
		FROM productos p
		INNER JOIN categorias c ON p.id_cat = c.id_cat
		INNER JOIN supermercados s ON c.id_sup = s.Id_sup
		INNER JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE p.id_pro = ? AND per.id_usr = ?
	`
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para eliminar producto ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso o producto no encontrado al eliminar - ID %d (userID %d)", id, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+producto+no+encontrado")
		return
	}

	_, err = a.db.Exec("DELETE FROM productos WHERE id_pro = ?", id)
	if err != nil {
		log.Printf("Error al eliminar producto ID %d (userID %d): %v", id, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+eliminar+el+producto")
		return
	}

	log.Printf("Producto eliminado exitosamente - ID %d, userID %d", id, userID)

	a.redirect(ctx, "/listar-productos?mensaje=Producto+eliminado+correctamente")
}
func (a *App) listarProductosPorCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a listar productos por categoría")
		a.redirect(ctx, "/")
		return
	}

	idCatStr := ctx.UserValue("id").(string)
	idCat, err := strconv.Atoi(idCatStr)
	if err != nil || idCat <= 0 {
		log.Printf("ID categoría inválido en listarProductosPorCategoria: %q (userID %d)", idCatStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Categoría+inválida")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM categorias c
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE c.id_cat = ? AND p.id_usr = ?`,
		idCat, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso en listarProductosPorCategoria (cat %d, userID %d): %v", idCat, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso para ver productos de categoría %d (userID %d)", idCat, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso")
		return
	}

	rows, err := a.db.Query(`
		SELECT p.id_pro, p.nombre, c.nombre AS cat_nombre, s.nombre AS super_nombre
		FROM productos p
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		WHERE p.id_cat = ?
		ORDER BY p.nombre ASC`,
		idCat,
	)
	if err != nil {
		log.Printf("Error al cargar productos de categoría %d (userID %d): %v", idCat, userID, err)
		a.renderHTML(ctx, "listar-productos.html", map[string]any{
			"Productos": []map[string]any{},
			"Error":     "No se pudieron cargar los productos de esta categoría. Intenta más tarde.",
			"Mensaje":   template.HTML(""),
			"UserID":    userID,
		})
		return
	}
	defer rows.Close()

	type Variante struct {
		ID     int             `json:"id,omitempty"`
		Nombre string          `json:"nombre"`
		Precio sql.NullFloat64 `json:"precio"`
	}

	type Producto struct {
		ID              int        `json:"id"`
		Nombre          string     `json:"nombre"`
		CategoriaNombre string     `json:"categoria_nombre"`
		SuperNombre     string     `json:"super_nombre"`
		Variantes       []Variante `json:"variantes"`
	}

	var productos []Producto

	for rows.Next() {
		var prod Producto
		if err := rows.Scan(&prod.ID, &prod.Nombre, &prod.CategoriaNombre, &prod.SuperNombre); err != nil {
			log.Printf("Error al escanear fila en listarProductosPorCategoria (cat %d): %v", idCat, err)
			continue
		}

		varRows, err := a.db.Query(`
			SELECT id_var, nombre, precio
			FROM variantes
			WHERE id_pro = ?
			ORDER BY nombre ASC`,
			prod.ID,
		)
		if err != nil {
			log.Printf("Error al cargar variantes para producto %d en cat %d: %v", prod.ID, idCat, err)

		} else {
			defer varRows.Close()
			for varRows.Next() {
				var v Variante
				if err := varRows.Scan(&v.ID, &v.Nombre, &v.Precio); err != nil {
					log.Printf("Error al escanear variante para producto %d: %v", prod.ID, err)
					continue
				}
				prod.Variantes = append(prod.Variantes, v)
			}
			if err := varRows.Err(); err != nil {
				log.Printf("Error al iterar variantes para producto %d: %v", prod.ID, err)
			}
		}

		productos = append(productos, prod)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en listarProductosPorCategoria (cat %d, userID %d): %v", idCat, userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Productos": productos,
		"Mensaje":   mensaje,
		"UserID":    userID,
		"Count":     len(productos),
	}

	log.Printf("Usuario %d cargó lista de productos de categoría %d - %d productos encontrados", userID, idCat, len(productos))

	a.renderHTML(ctx, "listar-productos.html", data)
}
func (a *App) mostrarSeleccionParaProductos(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a selección de supermercado para productos")
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para selección de productos (userID %d): %v", userID, err)
		a.renderHTML(ctx, "seleccionar-super-categoria-productos.html", map[string]any{
			"Error":   "No se pudieron cargar los supermercados disponibles. Intenta más tarde.",
			"UserID":  userID,
			"Mensaje": template.HTML(""),
		})
		return
	}
	defer rows.Close()

	type Supermercado struct {
		ID     int    `json:"id,omitempty"`
		Nombre string `json:"nombre"`
	}

	var supermercados []Supermercado

	for rows.Next() {
		var s Supermercado
		if err := rows.Scan(&s.ID, &s.Nombre); err != nil {
			log.Printf("Error al escanear supermercado en mostrarSeleccionParaProductos (userID %d): %v", userID, err)
			continue
		}
		supermercados = append(supermercados, s)
	}

	if err := rows.Err(); err != nil {
		log.Printf("Error al iterar filas en mostrarSeleccionParaProductos (userID %d): %v", userID, err)
	}

	mensajeRaw := string(ctx.QueryArgs().Peek("mensaje"))
	var mensaje template.HTML
	if mensajeRaw != "" {
		mensaje = template.HTML(mensajeRaw)
	}

	data := map[string]any{
		"Supermercados": supermercados,
		"Mensaje":       mensaje,
		"UserID":        userID,
		"Count":         len(supermercados),
	}

	log.Printf("Usuario %d cargó selector de supermercado para productos - %d opciones disponibles", userID, len(supermercados))

	a.renderHTML(ctx, "seleccionar-super-categoria-productos.html", data)
}

// ====================== VARIANTES (SUBPRODUCTOS) ======================

func (a *App) mostrarCrearVariante(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a crear variante")
		a.redirect(ctx, "/")
		return
	}

	idProStr := ctx.UserValue("id").(string)
	idPro, err := strconv.Atoi(idProStr)
	if err != nil || idPro <= 0 {
		log.Printf("ID producto inválido en mostrarCrearVariante: %q (userID %d)", idProStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Producto+inválido")
		return
	}

	var nombreProd, catNombre, superNombre string
	err = a.db.QueryRow(`
		SELECT p.nombre, c.nombre, s.nombre
		FROM productos p
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE p.id_pro = ? AND per.id_usr = ?`,
		idPro, userID,
	).Scan(&nombreProd, &catNombre, &superNombre)

	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("Producto no encontrado o sin permiso - ID %d (userID %d)", idPro, userID)
			a.redirect(ctx, "/listar-productos?mensaje=Producto+no+encontrado+o+sin+permiso")
			return
		}
		log.Printf("Error al cargar datos del producto para crear variante - ID %d (userID %d): %v", idPro, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+cargar+datos+del+producto")
		return
	}

	data := map[string]any{
		"ProductoID":     idPro,
		"ProductoNombre": nombreProd,
		"Categoria":      catNombre,
		"Supermercado":   superNombre,
		"UserID":         userID,
	}

	log.Printf("Usuario %d cargó formulario para crear variante del producto ID %d (%s)", userID, idPro, nombreProd)

	a.renderHTML(ctx, "crear-variante.html", data)
}
func (a *App) crearVariante(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de creación de variante no autenticado")
		a.redirect(ctx, "/")
		return
	}

	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	idProStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_pro")))
	precioStr := strings.TrimSpace(string(ctx.PostArgs().Peek("precio")))

	if nombre == "" || idProStr == "" {
		log.Printf("Creación de variante inválida - campos obligatorios vacíos (userID %d)", userID)
		a.redirect(ctx, "/listar-productos?mensaje=Complete+todos+los+campos+obligatorios")
		return
	}

	idPro, err := strconv.Atoi(idProStr)
	if err != nil || idPro <= 0 {
		log.Printf("ID producto inválido en creación de variante: %q (userID %d)", idProStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Producto+inválido")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM productos p
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE p.id_pro = ? AND per.id_usr = ?`,
		idPro, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para crear variante del producto %d (userID %d): %v", idPro, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso para crear variante en producto %d (userID %d)", idPro, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+para+este+producto")
		return
	}

	var precioNull sql.NullFloat64
	if precioStr != "" {
		precioFloat, err := strconv.ParseFloat(precioStr, 64)
		if err == nil {
			precioNull.Float64 = precioFloat
			precioNull.Valid = true
		} else {
			log.Printf("Precio inválido en creación de variante (producto %d): %q (userID %d)", idPro, precioStr, userID)
			a.redirect(ctx, "/listar-productos?mensaje=Precio+inválido")
			return
		}
	}

	_, err = a.db.Exec(`
		INSERT INTO variantes (nombre, id_pro, precio)
		VALUES (?, ?, ?)`,
		nombre, idPro, precioNull,
	)
	if err != nil {
		log.Printf("Error al crear variante para producto %d (userID %d): %v (nombre: %q)", idPro, userID, err, nombre)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+guardar+la+variante")
		return
	}

	var idCat int
	err = a.db.QueryRow("SELECT id_cat FROM productos WHERE id_pro = ?", idPro).Scan(&idCat)
	if err != nil {
		log.Printf("Error al obtener id_cat para redirección después de crear variante (producto %d): %v", idPro, err)
		idCat = 0
	}

	mensaje := "Variante agregada con éxito"

	log.Printf("Variante creada exitosamente - producto ID %d, nombre: %s, userID %d", idPro, nombre, userID)

	a.redirect(ctx, fmt.Sprintf("/listar-productos-categoria/%d?mensaje=%s", idCat, url.QueryEscape(mensaje)))
}
func (a *App) eliminarVariante(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de eliminación de variante no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idVarStr := ctx.UserValue("id").(string)
	idVar, err := strconv.Atoi(idVarStr)
	if err != nil || idVar <= 0 {
		log.Printf("ID variante inválido en eliminación: %q (userID %d)", idVarStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Variante+inválida")
		return
	}

	var count int
	checkQuery := `
		SELECT COUNT(*)
		FROM variantes v
		JOIN productos p ON v.id_pro = p.id_pro
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE v.id_var = ? AND per.id_usr = ?
	`
	err = a.db.QueryRow(checkQuery, idVar, userID).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para eliminar variante ID %d (userID %d): %v", idVar, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso o variante no encontrada al eliminar - ID %d (userID %d)", idVar, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+variante+no+encontrada")
		return
	}

	var idCat int
	err = a.db.QueryRow(`
		SELECT c.id_cat
		FROM variantes v
		JOIN productos p ON v.id_pro = p.id_pro
		JOIN categorias c ON p.id_cat = c.id_cat
		WHERE v.id_var = ?`,
		idVar,
	).Scan(&idCat)

	if err != nil {
		log.Printf("Error al obtener id_cat para redirección después de eliminar variante %d (userID %d): %v", idVar, userID, err)
		idCat = 0
	}

	_, err = a.db.Exec("DELETE FROM variantes WHERE id_var = ?", idVar)
	if err != nil {
		log.Printf("Error al eliminar variante ID %d (userID %d): %v", idVar, userID, err)
		a.redirect(ctx, fmt.Sprintf("/listar-productos-categoria/%d?mensaje=Error+al+eliminar+variante", idCat))
		return
	}

	log.Printf("Variante eliminada exitosamente - ID %d, userID %d", idVar, userID)

	a.redirect(ctx, fmt.Sprintf("/listar-productos-categoria/%d?mensaje=Variante+eliminada+correctamente", idCat))
}
func (a *App) mostrarEditarVariante(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de acceso no autenticado a editar variante")
		a.redirect(ctx, "/")
		return
	}

	idVarStr := ctx.UserValue("id").(string)
	idVar, err := strconv.Atoi(idVarStr)
	if err != nil || idVar <= 0 {
		log.Printf("ID variante inválido en mostrarEditarVariante: %q (userID %d)", idVarStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Variante+inválida")
		return
	}

	var nombre string
	var precio sql.NullFloat64
	var productoNombre, catNombre, superNombre string

	err = a.db.QueryRow(`
		SELECT v.nombre, v.precio, p.nombre, c.nombre, s.nombre
		FROM variantes v
		JOIN productos p ON v.id_pro = p.id_pro
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE v.id_var = ? AND per.id_usr = ?`,
		idVar, userID,
	).Scan(&nombre, &precio, &productoNombre, &catNombre, &superNombre)

	if err != nil {
		if err == sql.ErrNoRows {
			log.Printf("Variante no encontrada o sin permiso - ID %d (userID %d)", idVar, userID)
			a.redirect(ctx, "/listar-productos?mensaje=Variante+no+encontrada+o+sin+permiso")
			return
		}
		log.Printf("Error al cargar variante para edición - ID %d (userID %d): %v", idVar, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+cargar+datos+de+la+variante")
		return
	}

	precioValor := 0.0
	tienePrecio := precio.Valid
	if tienePrecio {
		precioValor = precio.Float64
	}

	data := map[string]any{
		"ID":              idVar,
		"Nombre":          nombre,
		"PrecioValor":     precioValor,
		"TienePrecio":     tienePrecio,
		"ProductoNombre":  productoNombre,
		"CategoriaNombre": catNombre,
		"Supermercado":    superNombre,
		"UserID":          userID,
	}

	log.Printf("Usuario %d cargó formulario para editar variante ID %d (%s) del producto %s", userID, idVar, nombre, productoNombre)

	a.renderHTML(ctx, "editar-variante.html", data)
}
func (a *App) actualizarVariante(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		log.Printf("Intento de actualización de variante no autenticado")
		a.redirect(ctx, "/")
		return
	}

	idVarStr := strings.TrimSpace(string(ctx.PostArgs().Peek("id_var")))
	nombre := strings.TrimSpace(string(ctx.PostArgs().Peek("nombre")))
	precioStr := strings.TrimSpace(string(ctx.PostArgs().Peek("precio")))

	if idVarStr == "" || nombre == "" {
		log.Printf("Actualización de variante inválida - campos obligatorios vacíos (userID %d)", userID)
		a.redirect(ctx, "/listar-productos?mensaje=ID+y+nombre+son+obligatorios")
		return
	}

	idVar, err := strconv.Atoi(idVarStr)
	if err != nil || idVar <= 0 {
		log.Printf("ID variante inválido en actualización: %q (userID %d)", idVarStr, userID)
		a.redirect(ctx, "/listar-productos?mensaje=ID+inválido")
		return
	}

	var count int
	err = a.db.QueryRow(`
		SELECT COUNT(*)
		FROM variantes v
		JOIN productos p ON v.id_pro = p.id_pro
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE v.id_var = ? AND per.id_usr = ?`,
		idVar, userID,
	).Scan(&count)

	if err != nil {
		log.Printf("Error al verificar permiso para actualizar variante ID %d (userID %d): %v", idVar, userID, err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		log.Printf("Sin permiso o variante no encontrada al actualizar - ID %d (userID %d)", idVar, userID)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+variante+no+encontrada")
		return
	}

	var precioNull sql.NullFloat64
	if precioStr != "" {
		precioFloat, err := strconv.ParseFloat(precioStr, 64)
		if err == nil {
			precioNull.Float64 = precioFloat
			precioNull.Valid = true
		} else {
			log.Printf("Precio inválido en actualización de variante %d (userID %d): %q", idVar, userID, precioStr)
			a.redirect(ctx, "/listar-productos?mensaje=Precio+inválido")
			return
		}
	}

	_, err = a.db.Exec(`
		UPDATE variantes 
		SET nombre = ?, precio = ? 
		WHERE id_var = ?`,
		nombre, precioNull, idVar,
	)
	if err != nil {
		log.Printf("Error al actualizar variante ID %d (userID %d): %v (nombre: %q)", idVar, userID, err, nombre)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+actualizar+la+variante")
		return
	}

	var idCat int
	err = a.db.QueryRow(`
		SELECT c.id_cat
		FROM variantes v
		JOIN productos p ON v.id_pro = p.id_pro
		JOIN categorias c ON p.id_cat = c.id_cat
		WHERE v.id_var = ?`,
		idVar,
	).Scan(&idCat)

	if err != nil {
		log.Printf("Error al obtener id_cat para redirección después de actualizar variante %d (userID %d): %v", idVar, userID, err)
		idCat = 0
	}

	mensaje := "Variante actualizada correctamente"

	log.Printf("Variante actualizada exitosamente - ID %d, nombre: %s, userID %d", idVar, nombre, userID)

	a.redirect(ctx, fmt.Sprintf("/listar-productos-categoria/%d?mensaje=%s", idCat, url.QueryEscape(mensaje)))
}
func (a *App) exportExcelHandler(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		ctx.SetBodyString("Debes iniciar sesión para exportar tus datos")
		return
	}

	f := excelize.NewFile()

	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		log.Printf("Error al crear estilo Excel para userID %d: %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error interno al generar el archivo Excel")
		return
	}

	// ==================== HOJA 1: SUPERMERCADOS ====================
	sheet1 := "Supermercados"
	f.NewSheet(sheet1)
	f.SetCellValue(sheet1, "A1", "ID")
	f.SetCellValue(sheet1, "B1", "Nombre")
	f.SetCellValue(sheet1, "C1", "Dirección")
	f.SetCellStyle(sheet1, "A1", "C1", style)
	f.SetColWidth(sheet1, "A", "A", 10)
	f.SetColWidth(sheet1, "B", "C", 40)

	rows1, err := a.db.Query(`
		SELECT s.Id_sup, s.nombre, s.direccion
		FROM supermercados s
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar supermercados para export Excel (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error al cargar tus supermercados")
		f.Close()
		return
	}
	defer rows1.Close()

	rowNum := 2
	for rows1.Next() {
		var id int
		var nombre, direccion string
		if err := rows1.Scan(&id, &nombre, &direccion); err != nil {
			log.Printf("Error al escanear supermercado en export Excel (userID %d): %v", userID, err)
			continue
		}
		f.SetCellValue(sheet1, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet1, fmt.Sprintf("B%d", rowNum), nombre)
		f.SetCellValue(sheet1, fmt.Sprintf("C%d", rowNum), direccion)
		rowNum++
	}

	// ==================== HOJA 2: CATEGORÍAS ====================
	sheet2 := "Categorías"
	f.NewSheet(sheet2)
	f.SetCellValue(sheet2, "A1", "ID")
	f.SetCellValue(sheet2, "B1", "Categoría")
	f.SetCellValue(sheet2, "C1", "Supermercado")
	f.SetCellStyle(sheet2, "A1", "C1", style)
	f.SetColWidth(sheet2, "A", "A", 10)
	f.SetColWidth(sheet2, "B", "C", 40)

	rows2, err := a.db.Query(`
		SELECT c.id_cat, c.nombre, s.nombre
		FROM categorias c
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos p ON s.Id_sup = p.id_sup
		WHERE p.id_usr = ?
		ORDER BY s.nombre ASC, c.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar categorías para export Excel (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error al cargar tus categorías")
		f.Close()
		return
	}
	defer rows2.Close()

	rowNum = 2
	for rows2.Next() {
		var id int
		var catNombre, superNombre string
		if err := rows2.Scan(&id, &catNombre, &superNombre); err != nil {
			log.Printf("Error al escanear categoría en export Excel (userID %d): %v", userID, err)
			continue
		}
		f.SetCellValue(sheet2, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet2, fmt.Sprintf("B%d", rowNum), catNombre)
		f.SetCellValue(sheet2, fmt.Sprintf("C%d", rowNum), superNombre)
		rowNum++
	}

	// ==================== HOJA 3: PRODUCTOS ====================
	sheet3 := "Productos"
	f.NewSheet(sheet3)
	f.SetCellValue(sheet3, "A1", "ID")
	f.SetCellValue(sheet3, "B1", "Producto")
	f.SetCellValue(sheet3, "C1", "Categoría")
	f.SetCellValue(sheet3, "D1", "Supermercado")
	f.SetCellStyle(sheet3, "A1", "D1", style)
	f.SetColWidth(sheet3, "A", "A", 10)
	f.SetColWidth(sheet3, "B", "D", 40)

	rows3, err := a.db.Query(`
		SELECT p.id_pro, p.nombre, c.nombre AS cat_nombre, s.nombre AS super_nombre
		FROM productos p
		JOIN categorias c ON p.id_cat = c.id_cat
		JOIN supermercados s ON c.id_sup = s.Id_sup
		JOIN permisos per ON s.Id_sup = per.id_sup
		WHERE per.id_usr = ?
		ORDER BY s.nombre ASC, c.nombre ASC, p.nombre ASC`,
		userID,
	)
	if err != nil {
		log.Printf("Error al cargar productos para export Excel (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error al cargar tus productos")
		f.Close()
		return
	}
	defer rows3.Close()

	rowNum = 2
	for rows3.Next() {
		var id int
		var prodNombre, catNombre, superNombre string
		if err := rows3.Scan(&id, &prodNombre, &catNombre, &superNombre); err != nil {
			log.Printf("Error al escanear producto en export Excel (userID %d): %v", userID, err)
			continue
		}
		f.SetCellValue(sheet3, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet3, fmt.Sprintf("B%d", rowNum), prodNombre)
		f.SetCellValue(sheet3, fmt.Sprintf("C%d", rowNum), catNombre)
		f.SetCellValue(sheet3, fmt.Sprintf("D%d", rowNum), superNombre)
		rowNum++
	}

	f.DeleteSheet("Sheet1")

	fileName := fmt.Sprintf("mis_datos_%d_%s.xlsx", userID, time.Now().Format("2006-01-02"))

	ctx.Response.Header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	ctx.Response.Header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")

	if err := f.Write(ctx); err != nil {
		log.Printf("Error al escribir Excel en respuesta (userID %d): %v", userID, err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString("Error al generar el archivo Excel")
		f.Close()
		return
	}

	f.Close()

	log.Printf("Export Excel exitoso - userID %d, archivo: %s", userID, fileName)
}
