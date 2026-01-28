-- Esquema para Serveur Super
DROP DATABASE IF EXISTS super_db;
CREATE DATABASE super_db;
USE super_db;

-- Tabla de usuarios
CREATE TABLE usuarios (
    id_usr INT AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL,
    correo VARCHAR(100) UNIQUE NOT NULL,
    password VARCHAR(255) NOT NULL,
    cookie VARCHAR(255)
);

-- Tabla de supermercados
CREATE TABLE supermercados (
    Id_sup INT AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL,
    direccion TEXT,
    id_user INT,
    FOREIGN KEY (id_user) REFERENCES usuarios(id_usr)
);

-- Tabla de permisos
CREATE TABLE permisos (
    id_perm INT AUTO_INCREMENT PRIMARY KEY,
    id_usr INT NOT NULL,
    id_sup INT NOT NULL,
    FOREIGN KEY (id_usr) REFERENCES usuarios(id_usr),
    FOREIGN KEY (id_sup) REFERENCES supermercados(Id_sup),
    UNIQUE (id_usr, id_sup)
);

-- Tabla de categorías
CREATE TABLE categorias (
    id_cat INT AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL,
    id_sup INT NOT NULL,
    FOREIGN KEY (id_sup) REFERENCES supermercados(Id_sup)
);

-- Tabla de productos
CREATE TABLE productos (
    id_pro INT AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL,
    id_cat INT NOT NULL,
    FOREIGN KEY (id_cat) REFERENCES categorias(id_cat)
);

-- Tabla de variantes (subproductos)
CREATE TABLE variantes (
    id_var INT AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL,
    id_pro INT NOT NULL,
    precio DECIMAL(10, 2),
    FOREIGN KEY (id_pro) REFERENCES productos(id_pro)
);


