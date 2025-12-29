package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"math/rand"
	"servidorsuper/config"
	"strconv"
	"time"

	"github.com/fasthttp/router"
	_ "github.com/go-sql-driver/mysql"
	"github.com/valyala/fasthttp"
	"github.com/xuri/excelize/v2"
)

var templates *template.Template

type App struct {
	db *sql.DB
}

func (a *App) testDB(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetBodyString("No autenticado")
		return
	}

	rows, err := a.db.Query("SELECT c.id_cat, c.nombre, s.nombre FROM categorias c JOIN supermercados s ON c.id_sup = s.Id_sup WHERE s.id_user = ?", userID)
	if err != nil {
		ctx.SetBodyString("ERROR EN QUERY: " + err.Error())
		fmt.Println("TEST DB ERROR:", err)
		return
	}
	defer rows.Close()

	var resultado string
	for rows.Next() {
		var id int
		var nombreCat, nombreSuper string
		rows.Scan(&id, &nombreCat, &nombreSuper)
		resultado += fmt.Sprintf("ID: %d, Categoría: %s, Super: %s\n", id, nombreCat, nombreSuper)
	}

	if resultado == "" {
		resultado = "No hay categorías para este usuario (o la tabla está vacía)"
	}

	ctx.SetBodyString(resultado)
}

func main() {
	db := config.Connect()
	defer db.Close()

	var err error
	templates, err = template.ParseGlob("templates/*.html")
	if err != nil {
		log.Fatal("ERROR CRÍTICO: No se pudieron cargar las plantillas HTML. Detalle: ", err)
	}
	log.Println("¡Plantillas cargadas correctamente! Encontrados:", len(templates.Templates()), "archivos")
	app := &App{db: db}
	r := router.New()

	// Rutas públicas
	r.GET("/", app.mostrarHomeOLogin)
	r.POST("/login", app.procesarLogin)
	r.POST("/register", app.procesarRegistro)
	r.GET("/logout", app.logout)
	r.GET("/test-db", app.testDB)

	// Rutas protegidas (requieren login)
	r.GET("/menu", app.mostrarMenu)
	r.GET("/supermercado", app.mostrarCrearSupermercado)
	r.GET("/api/supermercado", app.mostrarapiSupermercado)
	r.POST("/crear-supermercado", app.crearSupermercado)
	r.GET("/listar-super", app.listarSupermercados)
	r.GET("/editar-super/{id}", app.mostrarEditarSupermercado)
	r.POST("/actualizar-supermercado", app.actualizarSupermercado)
	r.GET("/eliminar-super/{id}", app.eliminarSupermercado)

	r.GET("/categoria", app.mostrarCrearCategoria)
	r.POST("/crear-categoria", app.crearCategoria)
	r.GET("/listar-categorias", app.listarCategorias)
	r.GET("/api/categorias", app.apiCategorias) // <<<<< ESTA ES LA IMPORTANTE
	r.GET("/editar-categoria/{id}", app.mostrarEditarCategoria)
	r.POST("/actualizar-categoria", app.actualizarCategoria)
	r.GET("/eliminar-categoria/{id}", app.eliminarCategoria)
	r.GET("/api/categorias-super/{id}", app.apiCategoriasPorSuper)

	r.GET("/producto", app.mostrarCrearProducto)
	r.POST("/crear-producto", app.crearProducto)
	r.GET("/listar-productos", app.listarProductos)
	r.GET("/editar-producto/{id}", app.mostrarEditarProducto)
	r.POST("/actualizar-producto", app.actualizarProducto)
	r.GET("/eliminar-producto/{id}", app.eliminarProducto)

	r.GET("/exportar-excel", app.exportExcelHandler)

	fmt.Println("Servidor corriendo en http://localhost:8080")
	log.Fatal(fasthttp.ListenAndServe(":8080", func(ctx *fasthttp.RequestCtx) {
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
		}
		ctx.Response.Header.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		ctx.Response.Header.Set("Access-Control-Allow-Headers", "Origin, Content-Type")
		if string(ctx.Method()) == "OPTIONS" {
			ctx.SetStatusCode(fasthttp.StatusOK)
			return
		}
		next(ctx)
	}
}

func (a *App) getUserID(ctx *fasthttp.RequestCtx) (int, bool) {
	cookie := ctx.Request.Header.Cookie("id_usr")
	cookie2 := ctx.Request.Header.Cookie("key")

	if len(cookie) == 0 {
		return 0, false
	}

	id, err := strconv.Atoi(string(cookie))
	if err != nil {
		return 0, false
	}
	var exists int
	err = a.db.QueryRow("SELECT 1 FROM usuarios WHERE id_usr = ? AND cookie = ?", id, string(cookie2)).Scan(&exists)
	if err != nil {
		fmt.Println(err)
		return 0, false
	}

	return id, true
}

func (a *App) redirect(ctx *fasthttp.RequestCtx, location string) {
	ctx.Redirect(location, fasthttp.StatusFound)
}

func (a *App) renderHTML(ctx *fasthttp.RequestCtx, name string, data any) {
	ctx.SetContentType("text/html; charset=utf-8")
	if templates == nil {
		fmt.Fprint(ctx, "<h1>Error fatal: Plantillas no cargadas</h1>")
		return
	}
	err := templates.ExecuteTemplate(ctx, name, data)
	if err != nil {
		// ESTE ES EL IMPORTANTE: te dice EXACTAMENTE qué línea del HTML falla
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprintf(ctx, "<h1>Error al renderizar la plantilla: %s</h1><pre>%v</pre>", name, err)
		log.Printf("ERROR RENDER %s: %v", name, err)
		return
	}
}

// ====================== LOGIN Y LOGOUT ======================

func (a *App) mostrarHomeOLogin(ctx *fasthttp.RequestCtx) {
	if _, ok := a.getUserID(ctx); ok {
		a.redirect(ctx, "/menu")
		return
	}
	// Siempre muestra el login.html limpio si no hay sesión
	a.renderHTML(ctx, "login.html", nil)
}

func (a *App) procesarRegistro(ctx *fasthttp.RequestCtx) {
	nombre := string(ctx.PostArgs().Peek("nombre"))
	correo := string(ctx.PostArgs().Peek("correo"))
	password := string(ctx.PostArgs().Peek("password"))

	if nombre == "" || correo == "" || password == "" {
		a.renderHTML(ctx, "login.html", map[string]string{"Error": "Todos los campos son obligatorios"})
		return
	}

	// Verificar si el correo ya existe
	var exists int
	err := a.db.QueryRow("SELECT 1 FROM usuarios WHERE correo = ?", correo).Scan(&exists)
	if err == nil {
		a.renderHTML(ctx, "login.html", map[string]string{"Error": "Este correo ya está registrado"})
		return
	} else if err != sql.ErrNoRows {
		fmt.Println("Error verificando correo:", err)
		a.renderHTML(ctx, "login.html", map[string]string{"Error": "Error interno al verificar correo"})
		return
	}

	// Insertar nuevo usuario
	// Si cookie es NOT NULL, ponemos valor vacío o NULL
	_, err = a.db.Exec("INSERT INTO usuarios (nombre, correo, password, cookie) VALUES (?, ?, ?, ?)", nombre, correo, password, "")
	if err != nil {
		fmt.Println("Error al registrar usuario:", err) // Esto te dice el error exacto en terminal
		a.renderHTML(ctx, "login.html", map[string]string{"Error": "Error al crear la cuenta. Intente con otro correo."})
		return
	}

	a.renderHTML(ctx, "login.html", map[string]string{"Error": "¡Cuenta creada con éxito! Ahora inicia sesión."})
}

func (a *App) procesarLogin(ctx *fasthttp.RequestCtx) {
	correo := string(ctx.PostArgs().Peek("username"))
	password := string(ctx.PostArgs().Peek("password"))

	var dbID int
	var dbPass string
	err := a.db.QueryRow("SELECT id_usr, password FROM usuarios WHERE correo = ?", correo).Scan(&dbID, &dbPass)

	if err != nil || err == sql.ErrNoRows || password != dbPass {
		// Login incorrecto: mostrar login con mensaje de error
		a.renderHTML(ctx, "login.html", map[string]string{
			"Error": "Correo o contraseña incorrectos",
		})
		return
	}

	// Login correcto: crear cookie
	cookie := fasthttp.AcquireCookie()
	cookie.SetKey("id_usr")
	cookie.SetValue(strconv.Itoa(dbID))
	cookie.SetExpire(time.Now().Add(24 * time.Hour))
	cookie.SetPath("/") // 🔹 MUY IMPORTANTE
	cookie.SetHTTPOnly(true)
	ctx.Response.Header.SetCookie(cookie)
	fasthttp.ReleaseCookie(cookie)

	llave := string(llave(30))

	cookie2 := fasthttp.AcquireCookie()
	cookie2.SetKey("key")
	cookie2.SetValue(llave)
	cookie2.SetExpire(time.Now().Add(24 * time.Hour))
	cookie2.SetPath("/") // 🔹 MUY IMPORTANTE
	cookie2.SetHTTPOnly(true)
	ctx.Response.Header.SetCookie(cookie2)
	fasthttp.ReleaseCookie(cookie2)

	log.Printf("Usuario %d logueado, redirigiendo a /menu", dbID)

	_, err = a.db.Exec("UPDATE usuarios SET cookie = ? WHERE id_usr = ?", llave, dbID)
	if err != nil {
		fmt.Println(err)
		return
	}

	// Redirigir al menú
	ctx.Redirect("/menu", fasthttp.StatusFound)
}

func llave(n int) []byte {
	letras := []byte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789")
	llave := make([]byte, n)
	for i := 0; i < n; i++ {
		llave[i] = letras[rand.Intn(len(letras))]
	}
	return llave
}

func (a *App) logout(ctx *fasthttp.RequestCtx) {
	cookie := fasthttp.AcquireCookie()
	cookie.SetKey("id_usr")
	cookie.SetValue("")
	cookie.SetPath("/") // 🔴 ESTO FALTABA
	cookie.SetHTTPOnly(true)
	cookie.SetExpire(time.Now().Add(-1 * time.Hour))
	ctx.Response.Header.SetCookie(cookie)
	fasthttp.ReleaseCookie(cookie)
	a.redirect(ctx, "/")
}

// ====================== MENÚ ======================

func (a *App) mostrarMenu(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		// No hay sesión, redirigir al login
		ctx.Redirect("/", fasthttp.StatusFound)
		return
	}

	// Debug opcional: confirmar que el usuario tiene sesión
	log.Printf("Usuario %d accediendo al menú", userID)

	// Renderizar menú
	mensaje := string(ctx.QueryArgs().Peek("mensaje"))
	a.renderHTML(ctx, "menu.html", map[string]any{
		"Mensaje": template.HTML(mensaje),
	})
}

// ====================== SUPERMERCADOS ======================

func (a *App) mostrarCrearSupermercado(ctx *fasthttp.RequestCtx) {
	if _, ok := a.getUserID(ctx); !ok {
		a.redirect(ctx, "/")
		return
	}
	a.renderHTML(ctx, "crear-super.html", nil)
}

func (a *App) crearSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	nombre := string(ctx.PostArgs().Peek("nombre"))
	direccion := string(ctx.PostArgs().Peek("direccion"))

	// Crear el supermercado
	res, err := a.db.Exec("INSERT INTO supermercados (nombre, direccion) VALUES (?, ?)", nombre, direccion)
	if err != nil {
		a.redirect(ctx, "/menu?mensaje=Error+al+crear+supermercado")
		return
	}

	// Obtener el ID del supermercado recién creado
	idSup64, err := res.LastInsertId()
	if err != nil {
		a.redirect(ctx, "/menu?mensaje=Error+al+obtener+ID")
		return
	}
	idSup := int(idSup64)

	// Dar permiso al usuario creador
	_, err = a.db.Exec("INSERT INTO permisos (id_usr, id_sup) VALUES (?, ?)", userID, idSup)
	if err != nil {
		fmt.Println("Error al asignar permiso:", err)
	}

	a.redirect(ctx, "/menu?mensaje=Supermercado+<strong>"+nombre+"</strong>+creado+correctamente")
}

func (a *App) listarSupermercados(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}
	rows, err := a.db.Query(`
    SELECT s.Id_sup, s.nombre, s.direccion
    FROM supermercados s
    JOIN permisos p ON s.Id_sup = p.id_sup
    WHERE p.id_usr = ?
    ORDER BY s.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar supermercados")
		return
	}
	defer rows.Close()

	type Super struct {
		ID        int
		Nombre    string
		Direccion string
	}
	var lista []Super
	for rows.Next() {
		var s Super
		rows.Scan(&s.ID, &s.Nombre, &s.Direccion)
		lista = append(lista, s)
	}

	mensaje := string(ctx.QueryArgs().Peek("mensaje"))
	a.renderHTML(ctx, "listar-super.html", map[string]any{
		"Supermercados": lista,
		"Mensaje":       template.HTML(mensaje),
	})
}

func (a *App) mostrarapiSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		return
	}
	rows, err := a.db.Query("SELECT Id_sup, nombre, direccion FROM supermercados WHERE id_usr = ? ORDER BY nombre", userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type Super struct {
		ID        int    `json:"ID"`
		Nombre    string `json:"Nombre"`
		Direccion string `json:"Direccion"`
	}
	var lista []Super
	for rows.Next() {
		var s Super
		rows.Scan(&s.ID, &s.Nombre, &s.Direccion)
		lista = append(lista, s)
	}

	ctx.SetContentType("application/json")
	jsonData, _ := json.Marshal(lista)
	ctx.SetBody(jsonData)
}

func (a *App) mostrarEditarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	var nombre, direccion string
	err = a.db.QueryRow(`
        SELECT s.nombre, s.direccion
        FROM supermercados s
        JOIN permisos p ON s.Id_sup = p.id_sup
        WHERE s.Id_sup = ? AND p.id_usr = ?`, id, userID).Scan(&nombre, &direccion)
	if err != nil {
		a.redirect(ctx, "/listar-super?mensaje=Supermercado+no+encontrado+o+sin+permiso")
		return
	}

	a.renderHTML(ctx, "editar-super.html", map[string]any{
		"Supermercado": map[string]any{
			"ID":        id,
			"Nombre":    nombre,
			"Direccion": direccion,
		},
	})
}

func (a *App) actualizarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := string(ctx.PostArgs().Peek("id"))
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	nombre := string(ctx.PostArgs().Peek("nombre"))
	direccion := string(ctx.PostArgs().Peek("direccion"))

	// Actualizar solo si el usuario tiene permiso
	_, err = a.db.Exec(`
        UPDATE supermercados s
        JOIN permisos p ON s.Id_sup = p.id_sup
        SET s.nombre = ?, s.direccion = ?
        WHERE s.Id_sup = ? AND p.id_usr = ?`, nombre, direccion, id, userID)
	if err != nil {
		fmt.Println("Error al actualizar supermercado:", err)
		a.redirect(ctx, "/listar-super?mensaje=Error+al+actualizar+o+sin+permiso")
		return
	}

	a.redirect(ctx, "/listar-super?mensaje=Supermercado+actualizado+correctamente")
}

func (a *App) eliminarSupermercado(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-super?mensaje=ID+inválido")
		return
	}

	_, err = a.db.Exec(`
        DELETE s FROM supermercados s
        JOIN permisos p ON s.Id_sup = p.id_sup
        WHERE s.Id_sup = ? AND p.id_usr = ?`, id, userID)
	if err != nil {
		fmt.Println("Error al eliminar supermercado:", err)
		a.redirect(ctx, "/listar-super?mensaje=Error+al+eliminar+o+sin+permiso")
		return
	}

	a.redirect(ctx, "/listar-super?mensaje=Supermercado+eliminado+correctamente")
}

// ====================== CATEGORÍAS ======================

func (a *App) mostrarCrearCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
    SELECT s.Id_sup, s.nombre
    FROM supermercados s
    JOIN permisos p ON s.Id_sup = p.id_sup
    WHERE p.id_usr = ?
    ORDER BY s.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar supermercados")
		return
	}
	defer rows.Close()

	var supers []map[string]any
	for rows.Next() {
		var id int
		var nombre string
		rows.Scan(&id, &nombre)
		supers = append(supers, map[string]any{"ID": id, "Nombre": nombre})
	}

	a.renderHTML(ctx, "crear-categoria.html", map[string]any{"Supermercados": supers})
}

func (a *App) apiCategoriasPorSuper(ctx *fasthttp.RequestCtx) {
	fmt.Println(">>> API CATEGORIAS POR SUPER LLAMADO") // Para ver en terminal

	ctx.SetContentType("application/json")

	_, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetBodyString("[]")
		return
	}

	idSupStr := ctx.UserValue("id").(string)
	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		fmt.Println(">>> ID_SUP inválido:", idSupStr)
		ctx.SetBodyString("[]")
		return
	}

	fmt.Println(">>> Cargando categorías para supermercado ID:", idSup)

	rows, err := a.db.Query(`
    SELECT id_cat, nombre 
    FROM categorias 
    WHERE id_sup = ? 
    ORDER BY nombre`, idSup)
	if err != nil {
		fmt.Println("Error query categorías por super:", err)
		ctx.SetBodyString("[]")
		return
	}
	defer rows.Close()

	type Cat struct {
		ID     int    `json:"ID"`
		Nombre string `json:"Nombre"`
	}

	var lista []Cat
	for rows.Next() {
		var cat Cat
		if err := rows.Scan(&cat.ID, &cat.Nombre); err != nil {
			continue
		}
		lista = append(lista, cat)
	}

	fmt.Println(">>> Categorías encontradas:", len(lista))

	jsonData, _ := json.Marshal(lista)
	ctx.SetBody(jsonData)
}

func (a *App) apiCategorias(ctx *fasthttp.RequestCtx) {
	fmt.Println(">>> /api/categorias llamado correctamente") // Para confirmar en terminal

	ctx.SetContentType("application/json")

	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		ctx.SetBodyString(`[]`) // Devuelve array vacío si no autenticado (evita error en JS)
		return
	}

	fmt.Println(">>> UserID autenticado:", userID) // Confirma que llega el 16

	rows, err := a.db.Query(`
        SELECT c.id_cat, c.nombre 
        FROM categorias c
        JOIN supermercados s ON c.id_sup = s.Id_sup
        WHERE s.id_user = ?
        ORDER BY c.nombre`, userID)
	if err != nil {
		fmt.Println("Error en query apiCategorias:", err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		ctx.SetBodyString(`[]`)
		return
	}
	defer rows.Close()

	type Cat struct {
		ID     int    `json:"id"`
		Nombre string `json:"nombre"`
	}

	var lista []Cat
	for rows.Next() {
		var cat Cat
		if err := rows.Scan(&cat.ID, &cat.Nombre); err != nil {
			continue
		}
		lista = append(lista, cat)
	}

	fmt.Println(">>> Categorías encontradas:", len(lista)) // Debería decir 4

	jsonData, _ := json.Marshal(lista)
	ctx.SetBody(jsonData)
}

func (a *App) crearCategoria(ctx *fasthttp.RequestCtx) {
	_, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	nombre := string(ctx.PostArgs().Peek("nombre"))
	if nombre == "" {
		a.redirect(ctx, "/menu?mensaje=El+nombre+es+obligatorio")
		return
	}

	idSupStr := string(ctx.PostArgs().Peek("id_sup"))
	idSup, err := strconv.Atoi(idSupStr)
	if err != nil || idSup <= 0 {
		a.redirect(ctx, "/menu?mensaje=Supermercado+inválido")
		return
	}

	_, err = a.db.Exec("INSERT INTO categorias (nombre, id_sup) VALUES (?, ?)", nombre, idSup)
	if err != nil {
		fmt.Println("Error al crear categoría:", err)
		a.redirect(ctx, "/menu?mensaje=Error+al+crear+categoría")
		return
	}

	a.redirect(ctx, "/menu?mensaje=Categoría+<strong>"+template.HTMLEscapeString(nombre)+"</strong>+creada+correctamente")
}

func (a *App) listarCategorias(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
    SELECT c.id_cat, c.nombre, s.nombre AS super_nombre
    FROM categorias c
    JOIN supermercados s ON c.id_sup = s.Id_sup
    JOIN permisos p ON s.Id_sup = p.id_sup
    WHERE p.id_usr = ?
    ORDER BY s.nombre, c.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar categorías")
		return
	}
	defer rows.Close()

	type Cat struct {
		ID                 int
		Nombre             string
		SupermercadoNombre string
	}

	var lista []Cat
	for rows.Next() {
		var cat Cat
		rows.Scan(&cat.ID, &cat.Nombre, &cat.SupermercadoNombre)
		lista = append(lista, cat)
	}

	mensaje := string(ctx.QueryArgs().Peek("mensaje"))
	a.renderHTML(ctx, "listar-categorias.html", map[string]any{
		"Categorias": lista,
		"Mensaje":    template.HTML(mensaje),
	})
}

func (a *App) mostrarEditarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-categorias?mensaje=Categoría+inválida")
		return
	}

	// Obtener los datos de la categoría y verificar que pertenece a un supermercado permitido
	var nombre string
	var idSup int
	err = a.db.QueryRow(`
        SELECT c.nombre, c.id_sup
        FROM categorias c
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos p ON s.id_sup = p.id_sup
        WHERE c.id_cat = ? AND p.id_usr = ?`, id, userID).Scan(&nombre, &idSup)
	if err != nil {
		fmt.Println("Error al cargar categoría para editar:", err)
		a.redirect(ctx, "/listar-categorias?mensaje=Categoría+no+encontrada+o+sin+permiso")
		return
	}

	// Cargar la lista de supermercados permitidos para este usuario
	rows, err := a.db.Query(`
        SELECT s.id_sup, s.nombre
        FROM supermercados s
        INNER JOIN permisos p ON s.id_sup = p.id_sup
        WHERE p.id_usr = ?
        ORDER BY s.nombre`, userID)
	if err != nil {
		fmt.Println("Error al cargar supermercados:", err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar supermercados")
		return
	}
	defer rows.Close()

	var supers []map[string]any
	for rows.Next() {
		var sID int
		var sNombre string
		err := rows.Scan(&sID, &sNombre)
		if err != nil {
			continue
		}
		supers = append(supers, map[string]any{
			"ID":       sID,
			"Nombre":   sNombre,
			"Selected": sID == idSup,
		})
	}

	// Renderizar el formulario de edición
	a.renderHTML(ctx, "editar-categoria.html", map[string]any{
		"Categoria": map[string]any{
			"ID":     id,
			"Nombre": nombre,
		},
		"Supermercados": supers,
	})
}

func (a *App) actualizarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	// Obtener datos del formulario
	idStr := ctx.FormValue("id")
	nombre := string(ctx.FormValue("nombre"))
	idSupStr := ctx.FormValue("id_sup")

	id, err := strconv.Atoi(string(idStr))
	if err != nil {
		a.redirect(ctx, "/listar-categorias?mensaje=ID+inválido")
		return
	}

	idSup, err := strconv.Atoi(string(idSupStr))
	if err != nil {
		a.redirect(ctx, "/listar-categorias?mensaje=Supermercado+inválido")
		return
	}

	if nombre == "" {
		a.redirect(ctx, "/listar-categorias?mensaje=Nombre+obligatorio")
		return
	}

	// Paso 1: Verificar que la categoría original pertenece al usuario (permiso)
	var count int
	checkQuery := `
        SELECT COUNT(*) 
        FROM categorias c
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos p ON s.id_sup = p.id_sup
        WHERE c.id_cat = ? AND p.id_usr = ?
    `
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)
	if err != nil || count == 0 {
		fmt.Println("Error o sin permiso al actualizar categoría:", err)
		a.redirect(ctx, "/listar-categorias?mensaje=Sin+permiso+o+categoría+no+encontrada")
		return
	}

	// Paso 2: Verificar que el NUEVO supermercado seleccionado también es permitido
	err = a.db.QueryRow("SELECT COUNT(*) FROM permisos WHERE id_usr = ? AND id_sup = ?", userID, idSup).Scan(&count)
	if err != nil || count == 0 {
		a.redirect(ctx, "/listar-categorias?mensaje=No+tienes+permiso+para+ese+supermercado")
		return
	}

	// Paso 3: Actualizar la categoría
	updateQuery := "UPDATE categorias SET nombre = ?, id_sup = ? WHERE id_cat = ?"
	_, err = a.db.Exec(updateQuery, nombre, idSup, id)
	if err != nil {
		fmt.Println("Error al actualizar categoría en BD:", err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+guardar")
		return
	}

	a.redirect(ctx, "/listar-categorias?mensaje=Categoría+actualizada+correctamente")
}

func (a *App) eliminarCategoria(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-categorias?mensaje=ID+inválido")
		return
	}

	// Verificar permiso - CORREGIDO con id_sup
	var count int
	checkQuery := `
        SELECT COUNT(*) 
        FROM categorias c
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos p ON s.id_sup = p.id_sup
        WHERE c.id_cat = ? AND p.id_usr = ?
    `
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)
	if err != nil {
		fmt.Println("Error al verificar permiso para eliminar categoría:", err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+verificar+permiso")
		return
	}

	if count == 0 {
		a.redirect(ctx, "/listar-categorias?mensaje=No+tienes+permiso+o+categoría+no+encontrada")
		return
	}

	// Eliminar
	deleteQuery := "DELETE FROM categorias WHERE id_cat = ?"
	_, err = a.db.Exec(deleteQuery, id)
	if err != nil {
		fmt.Println("Error al eliminar categoría:", err)
		a.redirect(ctx, "/listar-categorias?mensaje=Error+al+eliminar")
		return
	}

	a.redirect(ctx, "/listar-categorias?mensaje=Categoría+eliminada+correctamente")
}

// ====================== PRODUCTOS ======================

func (a *App) mostrarCrearProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	// Cargar supermercados del usuario
	rows, err := a.db.Query(`
    SELECT s.Id_sup, s.nombre
    FROM supermercados s
    JOIN permisos p ON s.Id_sup = p.id_sup
    WHERE p.id_usr = ?
    ORDER BY s.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar supermercados")
		return
	}
	defer rows.Close()

	var supers []map[string]any
	for rows.Next() {
		var id int
		var nombre string
		rows.Scan(&id, &nombre)
		supers = append(supers, map[string]any{"ID": id, "Nombre": nombre})
	}

	a.renderHTML(ctx, "crear-producto.html", map[string]any{"Supermercados": supers})
}

func (a *App) crearProducto(ctx *fasthttp.RequestCtx) {
	fmt.Println(">>> LLEGÓ EL POST DE CREAR PRODUCTO!!!") // Para confirmar en terminal

	_, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	nombre := string(ctx.PostArgs().Peek("nombre"))
	idCatStr := string(ctx.PostArgs().Peek("id_cat"))

	fmt.Println("Datos recibidos - nombre:", nombre, "id_cat:", idCatStr) // Para ver en terminal

	if nombre == "" || idCatStr == "" {
		a.redirect(ctx, "/menu?mensaje=Complete+todos+los+campos")
		return
	}

	idCat, err := strconv.Atoi(idCatStr)
	if err != nil {
		a.redirect(ctx, "/menu?mensaje=Categoría+inválida")
		return
	}

	_, err = a.db.Exec("INSERT INTO productos (nombre, id_cat) VALUES (?, ?)", nombre, idCat)
	if err != nil {
		fmt.Println("ERROR INSERT PRODUCTO:", err)
		a.redirect(ctx, "/menu?mensaje=Error+al+guardar")
		return
	}

	a.redirect(ctx, "/menu?mensaje=Producto+agregado+con+éxito")
}

func (a *App) listarProductos(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	rows, err := a.db.Query(`
        SELECT p.id_pro, p.nombre, c.nombre AS cat_nombre, s.nombre AS super_nombre
        FROM productos p
        INNER JOIN categorias c ON p.id_cat = c.id_cat
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE per.id_usr = ?
        ORDER BY s.nombre, c.nombre, p.nombre`, userID)
	if err != nil {
		// En caso de error, mostramos la plantilla con mensaje
		a.renderHTML(ctx, "listar-productos.html", map[string]any{
			"Productos": []map[string]any{},
			"Mensaje":   template.HTML("Error al cargar los productos. Intente más tarde."),
		})
		fmt.Println("Error query listarProductos:", err)
		return
	}
	defer rows.Close()

	type Prod struct {
		ID              int
		Nombre          string
		CategoriaNombre string
		SuperNombre     string
	}

	var lista []Prod
	for rows.Next() {
		var prod Prod
		err := rows.Scan(&prod.ID, &prod.Nombre, &prod.CategoriaNombre, &prod.SuperNombre)
		if err != nil {
			fmt.Println("Error escaneando fila de producto:", err)
			continue // salta la fila con error
		}
		lista = append(lista, prod)
	}

	mensaje := string(ctx.QueryArgs().Peek("mensaje"))

	a.renderHTML(ctx, "listar-productos.html", map[string]any{
		"Productos": lista,
		"Mensaje":   template.HTML(mensaje),
	})
}

func (a *App) mostrarEditarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil {
		a.redirect(ctx, "/listar-productos?mensaje=Producto+inválido")
		return
	}

	// Obtener datos del producto y verificar permiso
	var nombre string
	var idCat int
	err = a.db.QueryRow(`
        SELECT p.nombre, p.id_cat
        FROM productos p
        INNER JOIN categorias c ON p.id_cat = c.id_cat
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE p.id_pro = ? AND per.id_usr = ?`, id, userID).Scan(&nombre, &idCat)
	if err != nil {
		fmt.Println("Error al cargar producto para editar:", err)
		a.redirect(ctx, "/listar-productos?mensaje=Producto+no+encontrado+o+sin+permiso")
		return
	}

	// Cargar categorías permitidas para este usuario
	rows, err := a.db.Query(`
        SELECT c.id_cat, c.nombre
        FROM categorias c
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE per.id_usr = ?
        ORDER BY c.nombre`, userID)
	if err != nil {
		fmt.Println("Error al cargar categorías:", err)
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar categorías")
		return
	}
	defer rows.Close()

	var categorias []map[string]any
	for rows.Next() {
		var catID int
		var catNombre string
		err := rows.Scan(&catID, &catNombre)
		if err != nil {
			continue
		}
		categorias = append(categorias, map[string]any{
			"ID":       catID,
			"Nombre":   catNombre,
			"Selected": catID == idCat,
		})
	}

	// Renderizar formulario
	a.renderHTML(ctx, "editar-producto.html", map[string]any{
		"Producto": map[string]any{
			"ID":     id,
			"Nombre": nombre,
		},
		"Categorias": categorias,
	})
}

func (a *App) actualizarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	// Obtener datos del formulario
	idStr := string(ctx.PostArgs().Peek("id"))
	nombre := string(ctx.PostArgs().Peek("nombre"))
	idCatStr := string(ctx.PostArgs().Peek("id_cat"))

	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		a.redirect(ctx, "/listar-productos?mensaje=ID+inválido")
		return
	}

	idCat, err := strconv.Atoi(idCatStr)
	if err != nil || idCat <= 0 {
		a.redirect(ctx, "/listar-productos?mensaje=Categoría+inválida")
		return
	}

	if nombre == "" {
		a.redirect(ctx, "/listar-productos?mensaje=Nombre+obligatorio")
		return
	}

	// Paso 1: Verificar que el producto original pertenece al usuario
	var count int
	checkQuery := `
        SELECT COUNT(*) 
        FROM productos p
        INNER JOIN categorias c ON p.id_cat = c.id_cat
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE p.id_pro = ? AND per.id_usr = ?
    `
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)
	if err != nil || count == 0 {
		fmt.Println("Sin permiso o producto no encontrado al actualizar:", err)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+producto+no+encontrado")
		return
	}

	// Paso 2: Verificar que la NUEVA categoría pertenece a un supermercado permitido
	err = a.db.QueryRow(`
        SELECT COUNT(*) 
        FROM categorias c
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE c.id_cat = ? AND per.id_usr = ?`, idCat, userID).Scan(&count)
	if err != nil || count == 0 {
		a.redirect(ctx, "/listar-productos?mensaje=No+tienes+permiso+para+esa+categoría")
		return
	}

	// Paso 3: Actualizar el producto
	updateQuery := "UPDATE productos SET nombre = ?, id_cat = ? WHERE id_pro = ?"
	_, err = a.db.Exec(updateQuery, nombre, idCat, id)
	if err != nil {
		fmt.Println("Error al actualizar producto:", err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+guardar")
		return
	}

	a.redirect(ctx, "/listar-productos?mensaje=Producto+actualizado+correctamente")
}

func (a *App) eliminarProducto(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		a.redirect(ctx, "/")
		return
	}

	idStr := ctx.UserValue("id").(string)
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		a.redirect(ctx, "/listar-productos?mensaje=ID+inválido")
		return
	}

	// Paso 1: Verificar permiso
	var count int
	checkQuery := `
        SELECT COUNT(*) 
        FROM productos p
        INNER JOIN categorias c ON p.id_cat = c.id_cat
        INNER JOIN supermercados s ON c.id_sup = s.id_sup
        INNER JOIN permisos per ON s.id_sup = per.id_sup
        WHERE p.id_pro = ? AND per.id_usr = ?
    `
	err = a.db.QueryRow(checkQuery, id, userID).Scan(&count)
	if err != nil || count == 0 {
		fmt.Println("Sin permiso o producto no encontrado al eliminar:", err)
		a.redirect(ctx, "/listar-productos?mensaje=Sin+permiso+o+producto+no+encontrado")
		return
	}

	// Paso 2: Eliminar
	deleteQuery := "DELETE FROM productos WHERE id_pro = ?"
	_, err = a.db.Exec(deleteQuery, id)
	if err != nil {
		fmt.Println("Error al eliminar producto:", err)
		a.redirect(ctx, "/listar-productos?mensaje=Error+al+eliminar")
		return
	}

	a.redirect(ctx, "/listar-productos?mensaje=Producto+eliminado+correctamente")
}

func (a *App) exportExcelHandler(ctx *fasthttp.RequestCtx) {
	userID, ok := a.getUserID(ctx)
	if !ok {
		ctx.SetStatusCode(fasthttp.StatusUnauthorized)
		fmt.Fprint(ctx, "Debes iniciar sesión para exportar tus datos")
		return
	}

	f := excelize.NewFile()

	// ==================== HOJA 1: SUPERMERCADOS ====================
	sheet1 := "Supermercados"
	f.NewSheet(sheet1)
	f.SetCellValue(sheet1, "A1", "ID")
	f.SetCellValue(sheet1, "B1", "Nombre")
	f.SetCellValue(sheet1, "C1", "Dirección")

	rows1, err := a.db.Query(`
        SELECT s.Id_sup, s.nombre, s.direccion
        FROM supermercados s
        JOIN permisos p ON s.Id_sup = p.id_sup
        WHERE p.id_usr = ?
        ORDER BY s.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar tus supermercados")
		return
	}
	defer rows1.Close()

	rowNum := 2
	for rows1.Next() {
		var id int
		var nombre, direccion string
		rows1.Scan(&id, &nombre, &direccion)
		f.SetCellValue(sheet1, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet1, fmt.Sprintf("B%d", rowNum), nombre)
		f.SetCellValue(sheet1, fmt.Sprintf("C%d", rowNum), direccion)
		rowNum++
	}

	style, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	f.SetCellStyle(sheet1, "A1", "C1", style)
	f.SetColWidth(sheet1, "A", "A", 10)
	f.SetColWidth(sheet1, "B", "C", 30)

	// ==================== HOJA 2: CATEGORÍAS ====================
	sheet2 := "Categorías"
	f.NewSheet(sheet2)
	f.SetCellValue(sheet2, "A1", "ID")
	f.SetCellValue(sheet2, "B1", "Categoría")
	f.SetCellValue(sheet2, "C1", "Supermercado")

	rows2, err := a.db.Query(`
        SELECT c.id_cat, c.nombre, s.nombre
        FROM categorias c
        JOIN supermercados s ON c.id_sup = s.Id_sup
        JOIN permisos p ON s.Id_sup = p.id_sup
        WHERE p.id_usr = ?
        ORDER BY s.nombre, c.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar tus categorías")
		return
	}
	defer rows2.Close()

	rowNum = 2
	for rows2.Next() {
		var id int
		var catNombre, superNombre string
		rows2.Scan(&id, &catNombre, &superNombre)
		f.SetCellValue(sheet2, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet2, fmt.Sprintf("B%d", rowNum), catNombre)
		f.SetCellValue(sheet2, fmt.Sprintf("C%d", rowNum), superNombre)
		rowNum++
	}

	f.SetCellStyle(sheet2, "A1", "C1", style)
	f.SetColWidth(sheet2, "A", "A", 10)
	f.SetColWidth(sheet2, "B", "C", 30)

	// ==================== HOJA 3: PRODUCTOS ====================
	sheet3 := "Productos"
	f.NewSheet(sheet3)
	f.SetCellValue(sheet3, "A1", "ID")
	f.SetCellValue(sheet3, "B1", "Producto")
	f.SetCellValue(sheet3, "C1", "Categoría")
	f.SetCellValue(sheet3, "D1", "Supermercado")

	rows3, err := a.db.Query(`
        SELECT p.id_pro, p.nombre, c.nombre AS cat_nombre, s.nombre AS super_nombre
        FROM productos p
        JOIN categorias c ON p.id_cat = c.id_cat
        JOIN supermercados s ON c.id_sup = s.Id_sup
        JOIN permisos p2 ON s.Id_sup = p2.id_sup
        WHERE p2.id_usr = ?
        ORDER BY s.nombre, c.nombre, p.nombre`, userID)
	if err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error al cargar tus productos")
		return
	}
	defer rows3.Close()

	rowNum = 2
	for rows3.Next() {
		var id int
		var prodNombre, catNombre, superNombre string
		rows3.Scan(&id, &prodNombre, &catNombre, &superNombre)
		f.SetCellValue(sheet3, fmt.Sprintf("A%d", rowNum), id)
		f.SetCellValue(sheet3, fmt.Sprintf("B%d", rowNum), prodNombre)
		f.SetCellValue(sheet3, fmt.Sprintf("C%d", rowNum), catNombre)
		f.SetCellValue(sheet3, fmt.Sprintf("D%d", rowNum), superNombre)
		rowNum++
	}

	f.SetCellStyle(sheet3, "A1", "D1", style)
	f.SetColWidth(sheet3, "A", "A", 10)
	f.SetColWidth(sheet3, "B", "D", 30)

	// Eliminar hoja por defecto
	f.DeleteSheet("Sheet1")

	// Nombre del archivo
	fileName := fmt.Sprintf("mis_datos_%d_%s.xlsx", userID, time.Now().Format("2006-01-02"))

	ctx.Response.Header.Set("Content-Disposition", "attachment; filename="+fileName)
	ctx.Response.Header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")

	if err := f.Write(ctx); err != nil {
		ctx.SetStatusCode(fasthttp.StatusInternalServerError)
		fmt.Fprint(ctx, "Error generando el archivo Excel")
		log.Println("Error Excel:", err)
	}
	f.Close()
}
