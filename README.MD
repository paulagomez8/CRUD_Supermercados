
# Serveur Super – Sistema de Gestión para Supermercados 🛒

**Aplicación web completa en Go** para gestionar supermercados, categorías, productos y variantes, con autenticación segura, permisos granulares y exportación a Excel.

🔹 **Backend:** Go (Golang) + fasthttp (alta performance).
🔹 **Base de datos:** MySQL con esquemas optimizados.
🔹 **Frontend:** Templates HTML dinámicos + APIs REST.
🔹 **Seguridad:** Autenticación con bcrypt, cookies HTTPOnly, validación de permisos.
🔹 **Extras:** Exportación a Excel, manejo de errores robusto, logs detallados.

---

## 📌 Características principales
✅ **Gestión de supermercados**: CRUD completo con direcciones y permisos.
✅ **Categorías y productos**: Jerarquía clara con variantes (ej: "Manzana Roja", "Manzana Verde").
✅ **Autenticación segura**: Registro, login, logout y gestión de sesiones.
✅ **Permisos granulares**: Cada usuario solo ve sus propios datos.
✅ **Exportación a Excel**: Genera informes con un clic.
✅ **APIs REST**: Para integración con frontend dinámico o móviles.
✅ **Código modular**: Fácil de extender o personalizar.

---

## 🛠 Instalación
### Requisitos
- **Go 1.20+**
- **MySQL 8.0+**
- **Git**

### Pasos
1. **Clona el repositorio**:
   ```bash
   git clone https://github.com/paulagomez8/CRUD_Supermercados
   cd CRUD_Supermercados
