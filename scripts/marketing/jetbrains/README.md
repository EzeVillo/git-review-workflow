# Captura de JetBrains

La demo usa IntelliJ IDEA real en Linux, con el plugin compilado desde este checkout, la CLI real y el pull request descartable de `../fixture.cjs`.

```sh
sh scripts/marketing/run.sh jetbrains
```

`entrypoint.sh` compila una copia del plugin, `launch.sh` abre el IDE en un perfil descartable y `capture.cjs` hace la review con el puntero y el teclado. La versión del IDE es la `platformVersion` de `jetbrains-plugin/gradle.properties`.

`CaptureActivity.kt` se agrega únicamente a la copia del contenedor. Responde dónde están un control o un texto del editor, y muestra u oculta ventanas del IDE; no acciona el plugin.

- El IDE se ejecuta desde una copia en `/work/ide`: escribe en su propia carpeta y Gradle rechaza una caché modificada.
- Los botones del título del panel, como **Finish**, aparecen cuando el puntero está sobre el panel.
- El alto de la terminal se ajusta por coordenadas para la ventana de 1600 × 900. Si cambian el tema o la escala, revisar `tests.png`: tienen que verse los cinco tests.
- No iniciar una prueba de pago ni una sesión en el IDE.
