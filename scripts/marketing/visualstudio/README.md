# Captura de Visual Studio

La demo usa Visual Studio real, el VSIX publicado, la CLI de npm y el mismo pull request de 14 archivos que los otros clientes, en C#. Visual Studio sólo corre en Windows, así que en vez de un contenedor se graba en un runner Windows de GitHub Actions, que ya lo trae y se descarta al terminar. `ide.ps1` maneja el mouse y el teclado: fuera de GitHub Actions se niega a correr.

| Archivo | Qué hace |
| --- | --- |
| `prepare.cjs` | Crea el repositorio de ejemplo |
| `check-tests.sh` | En la imagen de .NET 8, comprueba que dos tests fallan antes de la corrección y que pasan los cinco después |
| `setup.ps1` | Instala FFmpeg, la CLI y la extensión en el runner, y corre los tests |
| `ide.ps1` | Mouse, teclado y búsqueda de controles por accesibilidad |
| `film.ps1` | Ensaya el editor y los tests, graba la review y comprueba el resultado |
| `workflow.yml` | El workflow, para copiar al repositorio temporal |

## Grabar

Se usa un repositorio **privado y temporal**, para no sumar corridas ni borradores al público. Crearlo y borrarlo requiere la autorización de Ezequiel.

1. Copiar `workflow.yml` a `.github/workflows/film.yml`, y los `.ps1`, `prepare.cjs` y el `GitReview.VS.vsix` del último release a `tools/`.
2. Actualizar en `setup.ps1` y `film.ps1` las versiones de la CLI y de la extensión.
3. Cada push graba una toma, en unos seis minutos. El artefacto `take` trae `raw.mp4`, `chapters.json`, `verification.json` y las capturas de cada paso.

La toma vale sólo si `log.txt` termina en `film complete`: ahí ya se comprobó que la rama es `review-fixes/rate-limit`, que sólo están staged la corrección y `.review/comments.md`, que la rama del PR no se movió y que pasan los cinco tests. Si falla, `failed.png` y `failed.txt` muestran la pantalla y los controles.

## Componer

Copiar `raw.mp4`, `chapters.json` y `verification.json` a `demo/marketing/visualstudio/`, extraer `reason.png` y escribir `cuts.json` con los recortes de las seis escenas (`open`, `read`, `fix`, `test`, `comment`, `finish`): el IDE del runner es lento y las esperas se cortan. Después, `run.sh --render visualstudio` y `run.sh --verify`.
