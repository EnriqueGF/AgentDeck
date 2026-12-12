# ◆ AgentDeck

Un lanzador de terminal para todos tus agentes de código (Claude Code, Codex, Kimi Code, Gemini (Antigravity `agy`) y OpenCode), hecho en Go con [Bubble Tea](https://github.com/charmbracelet/bubbletea). Funciona en Windows.

- **Sin permisos, siempre.** Cada agente arranca con su modo sin confirmaciones:
  - `--dangerously-skip-permissions` en Claude y Gemini (agy)
  - `--yolo` en Codex
  - `--auto` en Kimi
  - `permission=allow` en OpenCode
- **Perfiles.** Un mismo agente con distintos proveedores o modelos, por ejemplo Codex con perfiles de `config.toml` o Claude apuntando a otra API. Las claves API se leen de tus variables de usuario de Windows al lanzar y nunca se escriben en disco.
- **Varias cuentas por agente.** Cada cuenta vive en su propia carpeta (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `KIMI_CODE_HOME`, `GEMINI_CLI_HOME`…), así que puedes tener varias abiertas a la vez. Al crear una cuenta se copia tu configuración y se abre el login.
- **Restaurar sesiones.** El historial de Claude, Codex y Kimi de todas las cuentas aparece junto, con buscador. Cada sesión se restaura en su carpeta, con su cuenta y con su perfil.
- **Terminales.** Puedes abrir en ventana nueva, pestaña nueva o panel dividido de Windows Terminal, o en el mismo terminal. Las pestañas y los paneles van siempre a una ventana propia llamada `agentdeck`, y el panel se divide por el lado largo.
- **Gestión de ventanas.** La pestaña Ventanas lista los terminales abiertos; los de AgentDeck llevan `◆` en el título y salen arriba. Desde ahí puedes traerlos al frente, cerrarlos, minimizarlos, maximizarlos, colocarlos en mitades, cuartos o tercios, moverlos y cambiarles el tamaño, o ponerlos todos en mosaico o en cascada. Todo funciona con botones clicables o con el teclado. Por defecto todo se abre como administrador: AgentDeck se eleva una sola vez al arrancar.
- **Ratón.** Un clic selecciona y un doble clic abre, restaura o activa. También puedes hacer clic en las pestañas, en las etiquetas de arriba y en los atajos de abajo.

## Instalar

```powershell
go build -ldflags "-s -w" -o agentdeck.exe .
.\agentdeck.exe
```

Hace falta Go 1.22 o posterior. Windows Terminal y PowerShell 7 son opcionales; si no están, usa sus alternativas.

## Uso

| Tecla | Acción |
|---|---|
| `1` `2` `3` `4` / `Tab` | Lanzar · Sesiones · Cuentas · Ventanas |
| `⏎` `c` `r` | nueva sesión · continuar la última · selector de la herramienta |
| `←` `→` | cambiar la cuenta activa del agente |
| `/` `t` `p` | buscar sesiones · filtrar por agente · cambiar el perfil para restaurar |
| `n` `i` `x` | nueva cuenta · login · quitar cuenta |
| `⇧`/`Ctrl`/`Alt` + flechas | (Ventanas) mitades · mover · cambiar tamaño |
| `t` `c` `z` | (Ventanas) mosaico · cascada · maximizar |
| `d` `m` `A` | carpeta de trabajo · dónde abrir · admin global |
| `o` `R` | editar `~/.agentdeck/config.json` · recargarla |

Desde la línea de comandos:

```
agentdeck list
agentdeck run <perfil> [nueva|continuar|elegir]
agentdeck doctor [perfil]
```

## Configuración

`~/.agentdeck/config.json` se crea la primera vez. Cada perfil admite:

| Campo | Para qué sirve |
|---|---|
| `args` | argumentos extra para el agente |
| `env` | variables de entorno con valor fijo |
| `env_from_user` | variables copiadas de las de usuario de Windows; `ORIGEN=>DESTINO` las renombra |
| `unset_env` | variables que se quitan antes de lanzar |
| `pre` | líneas de PowerShell que se ejecutan antes de abrir el agente |
| `admin` | pide administrador para este perfil |
| `ignore_account` | el perfil usa clave API y no cuentas |
| `provider` | proveedor de Codex, para asociar cada sesión con su perfil |
