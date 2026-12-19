import type { ManualPageEntry } from './userManualData';

export const MANUAL_GROUPS_ES: { key: 'all' | ManualPageEntry['group']; label: string }[] = [
  { key: 'all', label: 'Todas las páginas (17)' },
  { key: 'fleet', label: 'Flota y Organizaciones' },
  { key: 'automation', label: 'Automatización y Políticas' },
  { key: 'security', label: 'Seguridad y Cumplimiento' },
  { key: 'support', label: 'Soporte Remoto y Observabilidad' },
  { key: 'config', label: 'Configuración' },
];

export const MANUAL_ENTRIES_ES: ManualPageEntry[] = [
  {
    id: 'endpoints',
    group: 'fleet',
    title: 'Equipos y Flota',
    purpose:
      'Tu lista central de todos los equipos registrados. Úsala para comprobar su disponibilidad en vivo, ver quién ha iniciado sesión, organizar los equipos en clientes y grupos, lanzar análisis rápidos y seleccionar equipos para llevarlos a otras páginas.',
    procedures: [
      {
        title: 'Filtrar y encontrar equipos concretos',
        steps: [
          'Usa el menú desplegable Organización en la cabecera superior derecha para centrarte en un cliente, o déjalo en Todas las organizaciones.',
          'Usa el filtro de Estado para alternar entre dispositivos Todos, En línea y Desconectados.',
          'Usa el cuadro de búsqueda de la tabla para coincidir con un nombre de host, un nombre de organización, una versión del SO, un usuario activo con sesión iniciada o un ID de dispositivo.',
        ],
      },
      {
        title: 'Mover un equipo o editar sus pertenencias a grupos',
        steps: [
          'Haz clic en la acción Editar (lápiz) en la fila del equipo.',
          'Elige la organización de destino si estás reasignando el dispositivo a otro cliente.',
          'Marca o desmarca Grupos globales de equipos (clases de dispositivos compartidas como Estaciones de trabajo, Portátiles, Servidores) y Grupos con alcance de organización (departamentos o sedes específicas del cliente).',
          'Haz clic en Guardar. La selección de objetivos para scripts, paquetes de software, actualizaciones, líneas base y reglas de monitorización refleja la nueva asignación de inmediato.',
        ],
      },
      {
        title: 'Seleccionar equipos para acciones masivas entre páginas',
        steps: [
          'Marca la casilla junto a uno o varios equipos (o marca la casilla de la cabecera para seleccionar todas las filas visibles actualmente).',
          'En la barra azul de acciones masivas que aparece sobre la tabla, haz clic en Analizar inventario o Analizar actualizaciones para ejecutar esas comprobaciones de inmediato.',
          'O cambia a Scripts Remotos, Software y Despliegues, Actualizaciones de Windows o Monitorización: tu selección queda fijada en la barra superior y rellena automáticamente los selectores de destino.',
          'Haz clic en Borrar en la barra superior cuando termines con esa selección.',
        ],
      },
      {
        title: 'Ir directamente al diagnóstico o al inventario',
        steps: [
          'Haz clic en el icono de Terminal en una fila en línea para abrir Diagnóstico en Vivo preconectado a ese dispositivo.',
          'Usa el icono de Inventario para saltar directamente a Monitorización y seguir inspeccionando.',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'Un equipo recién instalado aún no aparece.',
        fix: 'Espera de 15 a 30 segundos y haz clic en el botón Actualizar en la barra superior. Confirma que el instalador usó un token de registro válido y no revocado.',
      },
      {
        problem: 'Un equipo aparece Desconectado aunque esté encendido.',
        fix: 'Comprueba que el servicio de Windows RMMAgent se está ejecutando y que el tráfico HTTPS saliente por el puerto 443 o 8443 hacia el servidor RMM está permitido.',
      },
    ],
    tips: [
      'Si tu cuenta está limitada a organizaciones permitidas concretas, los equipos pertenecientes a otros clientes se ocultan automáticamente de esta lista.',
    ],
  },
  {
    id: 'orgs',
    group: 'fleet',
    title: 'Organizaciones y Grupos',
    purpose:
      'Construye tu jerarquía de clientes, clasifica equipos en grupos reutilizables para la selección de objetivos, y emite o revoca los tokens de registro necesarios para incorporar máquinas nuevas.',
    procedures: [
      {
        title: 'Crear, editar o eliminar una organización',
        steps: [
          'Abre la pestaña Organizaciones.',
          'Haz clic en Crear organización e introduce el Nombre de la organización, el Correo de contacto (opcional) y la Descripción.',
          'Haz clic en Guardar. Para actualizar datos de contacto o descripciones más adelante, haz clic en Editar en esa fila.',
          'Para eliminar una organización, mueve o elimina primero todos los equipos registrados asociados a ella: la consola impide eliminar organizaciones que no estén vacías para que ningún equipo quede huérfano.',
        ],
      },
      {
        title: 'Configurar Grupos globales de equipos (compartidos entre clientes)',
        steps: [
          'Abre la pestaña Grupos globales de equipos.',
          'Haz clic en Nuevo grupo, introduce un Nombre de grupo (por ejemplo, Portátiles, Controladores de dominio o Quioscos) y añade una Descripción opcional.',
          'Asigna equipos a estos grupos desde Equipos y Flota. Úsalos cuando vayas a desplegar la misma aplicación, línea base o política de actualización en todas las máquinas de ese tipo de cada cliente.',
        ],
      },
      {
        title: 'Configurar Grupos con alcance de organización (específicos de un cliente)',
        steps: [
          'Abre la pestaña Grupos con alcance de organización.',
          'Haz clic en Nuevo grupo con alcance de organización, elige la Organización, introduce un Nombre de grupo (por ejemplo, Contabilidad o Sucursal-Madrid) y guarda.',
          'Usa grupos con alcance de organización cuando una regla o un despliegue de software se aplique solo a un departamento o sede concreta dentro de un único cliente.',
        ],
      },
      {
        title: 'Crear, usar y revocar tokens de registro',
        steps: [
          'Abre la pestaña Tokens de registro y haz clic en Emitir token de registro.',
          'Asigna al token una Etiqueta clara (por ejemplo, "Acme Onboarding 2026") y selecciona la organización de destino.',
          'Opcionalmente, vincula grupos globales o con alcance de organización por defecto para que cada equipo instalado con ese token se coloque automáticamente en esos grupos.',
          'Copia el token y fornécelo durante la instalación del agente (parámetro del MSI o pregunta del instalador).',
          'Sigue la columna Uso para ver cuántos equipos usaron ese token. Haz clic en Revocar siempre que un token se filtre, se retire o termine su uso; los equipos ya registrados siguen conectados.',
        ],
      },
    ],
    tips: [
      'El icono Copiar en la barra superior siempre copia el primer token de registro activo (no revocado) para un arranque rápido.',
      'Revocar un token de registro nunca desconecta máquinas ya registradas; solo bloquea futuros registros nuevos.',
    ],
  },
  {
    id: 'scripts',
    group: 'automation',
    title: 'Scripts Remotos',
    purpose:
      'Escribe, guarda y ejecuta scripts en equipos individuales, organizaciones enteras o grupos de equipos, con salida en vivo en streaming, ejecución como usuario activo, cola para equipos sin conexión y aprobación opcional a dos personas.',
    procedures: [
      {
        title: 'Ejecutar un script puntual',
        steps: [
          'Elige al menos un objetivo mediante los cuatro selectores múltiples: Endpoints (máquinas individuales, preseleccionadas desde las casillas de Equipos y Flota), Organizaciones, Grupos globales de equipos o Grupos con alcance de organización. Puedes mezclar varios endpoints y varios grupos en la misma ejecución.',
          'Revisa las etiquetas de los objetivos seleccionados debajo de los selectores (o haz clic en Borrar objetivos para empezar de nuevo). Firmar y ejecutar permanece deshabilitado hasta que se seleccione al menos un objetivo.',
          'Introduce un Nombre de script claro para que la ejecución sea fácil de encontrar después en Tareas y Actividad.',
          'Selecciona Shell: PowerShell 5.1 (integrado en todo host Windows), PowerShell 7 (pwsh), Intérprete de comandos (cmd) o Bash.',
          'Selecciona Contexto de ejecución: SYSTEM (se ejecuta en silencio como servicio de fondo con privilegios de administrador) o Usuario activo (se ejecuta en la sesión de escritorio del usuario de Windows con sesión iniciada).',
          'Escribe o pega tus comandos en Código del script y haz clic en Firmar y ejecutar.',
          'El panel de Salida de Tareas en Vivo se abre automáticamente en la parte inferior mostrando la salida stdout/stderr en tiempo real y el código de salida.',
        ],
      },
      {
        title: 'Guardar un script en la biblioteca y reutilizarlo después',
        steps: [
          'Después de probar un script, mantén un Nombre de script, Shell y Contexto de ejecución claros y haz clic en Guardar script.',
          'El script aparece en la tabla Scripts guardados en el lado derecho de la página.',
          'Haz clic en Cargar en cualquier fila de script guardado para rellenar el editor (listo para ajustarlo o ejecutarlo de nuevo de inmediato).',
        ],
      },
      {
        title: 'Responder cuando la aprobación a dos personas (cuatro ojos) está activada',
        steps: [
          'Si Requerir aprobación de scripts a dos personas está activado en OIDC y Autenticación, hacer clic en Ejecutar script envía una solicitud de aprobación en lugar de ejecutarlo al instante.',
          'Un segundo operador autorizado debe abrir OIDC y Autenticación → Aprobaciones de scripts, revisar el texto del script y los objetivos, y hacer clic en Aprobar.',
          'Una vez aprobado, el script se envía automáticamente y los resultados aparecen en Tareas y Actividad.',
        ],
      },
    ],
    tables: [
      {
        title: 'Elegir el Shell y el Contexto de ejecución adecuados',
        headers: ['Opción', 'Cuándo usarla', 'Notas'],
        rows: [
          ['PowerShell 5.1', 'Opción predeterminada para Windows 10/11 y Server', 'Siempre preinstalado; úsalo para CIM/WMI, servicios y roles de Windows.'],
          ['PowerShell 7 (pwsh)', 'Scripts multiplataforma o modernos de PS', 'Requiere PowerShell 7 instalado (disponible en el Catálogo integrado).'],
          ['CMD', 'Comandos de batch simples o herramientas heredadas', 'Bueno para comprobaciones rápidas de ipconfig, netsh o CLI en una sola línea.'],
          ['Bash', 'Agentes Linux o entornos WSL/Git Bash', 'Requiere bash en el endpoint de destino.'],
          ['SYSTEM', 'Reparaciones, instalaciones, registro, tareas en segundo plano', 'Sin interfaz de escritorio; privilegios completos del sistema local.'],
          ['Usuario activo', 'Unidades mapeadas, perfil de usuario, aplicaciones por usuario', 'Requiere un usuario con sesión iniciada en el escritorio de Windows.'],
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'Un script permanece en cola en lugar de empezar de inmediato.',
        fix: 'El equipo de destino probablemente está sin conexión o esperando la aprobación de cuatro ojos. Revisa Tareas y Actividad y Aprobaciones de scripts.',
      },
      {
        problem: 'Un script agota el tiempo de espera y se detiene sin más salida.',
        fix: 'Busca preguntas interactivas (Read-Host, pause, diálogos de confirmación). Pasa siempre flags silenciosos (-Confirm:$false, -Force, /y) en los scripts no atendidos.',
      },
    ],
    tips: [
      'Evita codificar contraseñas o secretos directamente en los scripts. Cuando una tarea se atasca o agota el tiempo en Windows, todos los procesos secundarios generados por el script se limpian automáticamente.',
    ],
  },
  {
    id: 'apps',
    group: 'automation',
    title: 'Software y Despliegues',
    purpose:
      'Tu banco de trabajo completo para la entrega de software en estado deseado. Gestiona instaladores subidos y aplicaciones del catálogo en Paquetes, asigna y supervisa despliegues en toda la flota con reintentos automáticos en Despliegues, y obtén recetas ya preparadas del Catálogo integrado (22 aplicaciones de Windows preconfiguradas).',
    prerequisites: [
      'Los equipos de destino deben estar registrados. Las máquinas sin conexión reciben automáticamente los paquetes asignados la próxima vez que se conecten.',
      'Para paquetes basados en WinGet, el endpoint Windows de destino debe tener WinGet disponible.',
    ],
    procedures: [
      {
        title: '1. Añadir una aplicación rápidamente desde el Catálogo integrado (recomendado)',
        steps: [
          'Haz clic en la pestaña Catálogo integrado (lista 22 planos de Windows listos para usar como 7-Zip, Google Chrome, Firefox ESR, Git, VS Code, VLC, KeePassXC, Notepad++, PowerShell 7, RustDesk, WireGuard, Zabbix Agent 2, Wazuh Agent y más).',
          'Lee la descripción de la tarjeta, la etiqueta del tipo de instalador (msi, innosetup, nsis, exe, etc.), la categoría y la versión.',
          'Haz clic en Añadir al repositorio en la tarjeta que quieras. La consola resuelve la última versión disponible, descarga y prepara el instalador en el almacenamiento del repositorio, calcula su hash de integridad SHA-256 y crea una entrada de paquete.',
          'Cambia a la pestaña Paquetes: el paquete recién añadido ya está listo para desplegarse.',
        ],
      },
      {
        title: '2. Subir tu propio paquete de software personalizado',
        steps: [
          'Haz clic en Subir paquete en la cabecera superior derecha de la página.',
          'Introduce el Nombre del paquete y la Versión (usa números semánticos limpios como 2.4.1 para que la comparación de versiones funcione correctamente).',
          'Elige el Tipo de instalador: Windows MSI (.msi), Ejecutable (.exe), Inno Setup (.exe), NSIS (.exe) o ID de WinGet.',
          'Si elegiste ID de WinGet, introduce el ID exacto del paquete (por ejemplo, VideoLAN.VLC). En caso contrario, haz clic en Elegir archivo y adjunta el binario del instalador.',
          'Rellena los Argumentos silenciosos (separados por espacios). Para paquetes MSI, /qn /norestart viene preseleccionado. Para Inno Setup, usa /VERYSILENT /NORESTART; para NSIS, usa /S.',
          'Haz clic en Subir a SeaweedFS. Una vez subido, el paquete aparece en la tabla Paquetes con su tamaño y su hash SHA-256.',
        ],
      },
      {
        title: '3. Desplegar un paquete en endpoints, una organización o un grupo',
        steps: [
          'Abre la pestaña Paquetes y filtra con el cuadro de búsqueda si es necesario (coincide con nombre, slug de plantilla o tipo de instalador).',
          'Haz clic en Desplegar en la fila del paquete deseado para abrir el modal de despliegue.',
          'Elige el Alcance del destino: Endpoints seleccionados (usa las casillas de Equipos y Flota, o recurre al primer endpoint en línea si no hay ninguno seleccionado), Organización completa o Grupo global de equipos.',
          'Si el paquete procede de una plantilla YAML parametrizada (por ejemplo Zabbix Agent 2), rellena todos los campos de parámetros mostrados. Las macros por defecto como {{device.hostname}} se rellenan automáticamente por endpoint para que cada equipo se registre de forma única.',
          'Deja sin marcar "Forzar reinstalación aunque ya se detecte" para instalaciones normales en estado deseado (los equipos que ya tienen la versión coincidente o posterior se omiten limpiamente). Márcala solo cuando repares una instalación rota o vuelvas a ejecutarla con parámetros distintos.',
          'Haz clic en Asignar despliegue. El panel de Salida de Tareas en Vivo se abre con la salida del primer trabajo, y cada dispositivo objetivo recibe una fila de despliegue rastreada.',
        ],
      },
      {
        title: '4. Buscar actualizaciones disponibles y actualizar aplicaciones desplegadas',
        steps: [
          'Haz clic en Comprobar actualizaciones en la cabecera superior derecha de la página.',
          'Espera al resumen emergente que indica cuántos paquetes se han comprobado y cuántos tienen versiones más nuevas disponibles.',
          'Los paquetes con una versión más reciente muestran una etiqueta morada "Actualización: vX.Y.Z" en la columna Versión y un botón Actualizar en Acciones.',
          'Haz clic en Actualizar en la fila de un paquete. La consola descarga la nueva versión del instalador, actualiza la entrada del repositorio y empuja automáticamente la actualización a los equipos ya asignados a ese paquete.',
        ],
      },
      {
        title: '5. Supervisar el progreso, resolver fallos, reintentar o eliminar',
        steps: [
          'Abre la pestaña Despliegues.',
          'Usa el menú desplegable de filtro de Estado para centrarte en Todos los despliegues, Pendientes, En curso, Instalados o Fallidos.',
          'Inspecciona las cadenas de versiones Objetivo vs. Instalada y el contador de Intentos (los reintentos automáticos se ejecutan hasta 3 intentos, por ejemplo cuando Windows Installer está temporalmente ocupado con el código de salida 1618).',
          'Si un despliegue muestra Fallido, lee el resumen de error en rojo justo debajo de la etiqueta de estado y haz clic en la ejecución correspondiente en Tareas y Actividad para inspeccionar la salida completa del instalador.',
          'Haz clic en Reintentar para volver a encolar de inmediato un despliegue fallido o bloqueado (fuerza un nuevo intento de instalación).',
          'Haz clic en Eliminar para cancelar y borrar una asignación de despliegue (esto elimina la asignación en estado deseado; no desinstala la aplicación del equipo).',
        ],
      },
    ],
    tables: [
      {
        title: 'Significado de los estados de despliegue',
        headers: ['Estado', 'Significado', 'Qué hacer'],
        rows: [
          ['pending', 'Asignado y en espera de empezar (el dispositivo puede estar sin conexión o en cola).', 'Espera la conexión del equipo; verifica el estado en línea si sigue pendiente.'],
          ['in_progress', 'El agente está descargando, verificando el SHA-256 o ejecutando el instalador.', 'Deja que termine (el tiempo de espera típico del instalador suele ser de 10 minutos).'],
          ['installed', 'El instalador tuvo éxito y la comprobación de detección pasó.', 'No se necesita ninguna acción. Las versiones Objetivo e Instalada coinciden.'],
          ['failed', 'Fallido tras un error o con los intentos agotados.', 'Lee el último mensaje de error y el registro de Tareas y Actividad, corrige la causa raíz y haz clic en Reintentar.'],
        ],
      },
      {
        title: 'Flags habituales de instalación silenciosa por tipo de instalador',
        headers: ['Tipo de instalador', 'Argumentos silenciosos habituales', 'Consejo'],
        rows: [
          ['msi', '/qn /norestart', 'Añade propiedades públicas de MSI como INSTALLDIR="C:\\App" o ALLUSERS=1.'],
          ['inno', '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-', 'Muchos instaladores de Inno aceptan /DIR="C:\\Path" y /TASKS=...'],
          ['nsis', '/S', '¡/S con mayúsculas sensibles! El parámetro opcional /D=C:\\Path debe ir al final y sin comillas.'],
          ['exe', 'Varía según el proveedor (/silent, /quiet, /S)', 'Prueba siempre manualmente una vez un EXE del proveedor para confirmar que nunca muestra un aviso de interfaz.'],
          ['winget', 'Gestionado automáticamente por el ID de WinGet', 'Usa el identificador exacto de WinGet de Microsoft (p. ej., Mozilla.Firefox.ESR).'],
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'MSI falló con el código de salida 1618.',
        fix: 'Otro proceso de Windows Installer se estaba ejecutando al mismo tiempo (a menudo Windows Update). Se reintenta automáticamente, o haz clic en Reintentar cuando termine la otra instalación.',
      },
      {
        problem: 'Apareció el código de salida 3010: ¿es un fallo?',
        fix: 'No. El código de salida 3010 significa "Éxito, se requiere reiniciar para terminar". Se trata como una instalación correcta cuando aparece en success_exit_codes.',
      },
      {
        problem: 'El despliegue indica instalado, u omitido, con la versión equivocada.',
        fix: 'Revisa detection_rule de la plantilla. Si necesitas ejecutar el instalador de todos modos (por ejemplo tras cambiar parámetros personalizados), despliega de nuevo con "Forzar reinstalación aunque ya se detecte" marcada.',
      },
      {
        problem: 'Un EXE personalizado se colgó hasta agotar el tiempo de espera.',
        fix: 'Probablemente el EXE mostró una ventana modal invisible o un aviso de EULA esperando un clic. Verifica su flag silencioso no atendido e inténtalo de nuevo.',
      },
      {
        problem: 'La comprobación de actualizaciones no muestra ninguna actualización para un paquete personalizado.',
        fix: 'Los paquetes subidos manualmente sin plantilla YAML no tienen origen externo salvo que estén vinculados a una plantilla YAML con detección de origen configurada o inferida automáticamente desde una URL de GitHub o directa.',
      },
    ],
    tips: [
      'Antes de desplegar una aplicación en una organización completa, pruébala en un equipo piloto mediante Endpoints seleccionados.',
      'Asignar un paquete a un grupo global de equipos o a una organización lo convierte en estado deseado: las máquinas recién registradas en ese alcance lo reciben automáticamente.',
      'Cada instalador descargado se verifica contra su suma de comprobación SHA-256 en el endpoint antes de ejecutarse.',
      'Usa el Estudio de Plantillas YAML siempre que quieras paquetes personalizados repetibles con parámetros, reglas de detección, comprobaciones automáticas de actualizaciones y herencia.',
    ],
  },
  {
    id: 'studio',
    group: 'automation',
    title: 'Estudio de Plantillas YAML',
    purpose:
      'Crea, valida, prueba la detección de origen externo e instancia plantillas YAML reutilizables. Las plantillas separan la mecánica base del instalador (20 perfiles de instalador integrados) de las definiciones de cada aplicación (22 paquetes integrados más tus plantillas personalizadas), eliminando errores de copiar y pegar.',
    procedures: [
      {
        title: '1. Explorar e inspeccionar plantillas existentes',
        steps: [
          'Usa el cuadro de búsqueda de la izquierda para filtrar por nombre visible, slug o categoría.',
          'Usa el menú desplegable de tipo para alternar entre Todos los tipos, Paquetes (aplicaciones desplegables) e Instaladores base (familias de instaladores reutilizables como msi, innosetup, nsis, wix, msix, winget, zip, electron-builder, tauri, velopack, installshield y más).',
          'Haz clic en cualquier tarjeta para cargar su YAML en el editor y ver su Cadena resuelta (p. ej., zabbix-agent2 → msi), el Tipo de instalador y los Argumentos silenciosos en el cuadro de vista previa debajo del editor.',
          'Las plantillas integradas muestran una etiqueta "Integrada" y son de solo lectura: úsalas como ejemplos limpios para copiar o ampliar.',
        ],
      },
      {
        title: '2. Crear una plantilla YAML personalizada desde cero',
        steps: [
          'Haz clic en Nueva plantilla YAML en la cabecera superior derecha. Se carga en el editor una plantilla inicial funcional para MSI.',
          'Elige un slug único en minúsculas (solo letras, dígitos, guiones y guiones bajos, máx. 64 caracteres; por ejemplo my-company-agent).',
          'Define extends para heredar valores por defecto de un instalador base integrado (por ejemplo msi, innosetup, nsis, wix, zip o winget) o de otra plantilla.',
          'Rellena name, version, category, description, download_url y filename (o winget_id cuando extiendas winget).',
          'Opcionalmente añade silent_args, success_exit_codes, timeout_seconds, detection_rule, parameters y upstream (consulta las tablas de referencia y los ejemplos completos más abajo).',
          'Haz clic en Validar para ejecutar la comprobación completa de herencia en el servidor. Ten en cuenta que el editor también colorea el YAML, ofrece autocompletado contextual (pulsa Ctrl+Space) y ejecuta un verificador de sintaxis en tiempo real con marcadores de línea debajo.',
          'Cuando sea válida, haz clic en Guardar (se deshabilita automáticamente si el verificador en vivo encuentra errores de sintaxis). Tu plantilla aparece en la lista de la izquierda con una etiqueta morada "Personalizada".',
        ],
      },
      {
        title: '3. Probar la detección de versiones del origen externo (Comprobar origen)',
        steps: [
          'Selecciona cualquier plantilla de paquete guardada (integrada o personalizada) en la lista de la izquierda.',
          'Haz clic en Comprobar origen en la barra de herramientas del editor.',
          'Revisa el banner de Resolución del origen que muestra qué proveedor se ejecutó (explícito o inferido automáticamente), la última versión encontrada, la URL de descarga resuelta y cualquier aviso.',
          'Si Comprobar origen encuentra la versión y la URL correctas, puedes apoyarte en Software y Despliegues → Comprobar actualizaciones y Actualizar con un solo clic.',
        ],
      },
      {
        title: '4. Instanciar una plantilla en el repositorio de software',
        steps: [
          'Selecciona una plantilla de paquete guardada y haz clic en Instanciar en la barra de herramientas del editor.',
          'El servidor resuelve la versión del paquete, prepara el binario en el almacenamiento del repositorio, registra su hash SHA-256 y lo añade a Software y Despliegues → Paquetes listo para desplegar.',
          'Nota: guarda tus cambios primero antes de hacer clic en Instanciar: instancia la versión guardada.',
        ],
      },
      {
        title: '5. Personalizar o sobrescribir ajustes heredados limpiamente',
        steps: [
          'Cuando extiendas una plantilla base (como msi o innosetup), los silent_args que indiques normalmente se añaden a los flags del padre.',
          'Para reemplazar por completo los silent_args del padre en lugar de añadirlos, agrega replace_silent_args: true.',
          'Para descartar un parámetro heredado que no quieras que los técnicos vean en el modal de despliegue, lista su clave en exclude_parameters (por ejemplo exclude_parameters: [INSTALLDIR]).',
        ],
      },
      {
        title: '6. Editar o eliminar una plantilla personalizada',
        steps: [
          'Haz clic en la tarjeta de tu plantilla personalizada en la izquierda, realiza cambios, haz clic en Validar y haz clic en Guardar.',
          'Para eliminar una plantilla personalizada no usada, haz clic en Eliminar y confirma el aviso. Las plantillas integradas no se pueden eliminar.',
        ],
      },
    ],
    tables: [
      {
        title: 'Referencia completa de campos YAML',
        headers: ['Campo', '¿Obligatorio?', 'Propósito y valores'],
        rows: [
          ['slug', 'Sí', 'ID único en minúsculas (a-z, 0-9, -, _, máx. 64 caracteres). Ejemplo: acme-vpn-client.'],
          ['kind', 'No', 'package (predeterminado, aplicación desplegable) o installer (perfil base reutilizable).'],
          ['extends', 'No', 'Slug de la plantilla padre para heredar flags, códigos de salida, tiempo de espera y parámetros (p. ej., msi, innosetup, nsis, winget).'],
          ['name', 'Sí', 'Nombre visible amigable que se muestra en Catálogo y Despliegues.'],
          ['version', 'No', 'Cadena de versión inicial/de reserva (p. ej., "7.0.32" o "latest").'],
          ['category', 'No', 'Etiqueta de agrupación mostrada en el Catálogo (p. ej., Monitoring, Browsers, Security, Utilities).'],
          ['description', 'No', 'Explicación breve que se muestra a los operadores en la tarjeta del Catálogo integrado.'],
          ['installer_type', 'Heredado', 'msi | exe | zip | winget (normalmente heredado de extends).'],
          ['download_url', 'Paquete*', 'URL HTTPS directa para descargar el instalador (*no obligatoria cuando se usa winget_id).'],
          ['filename', 'No', 'Nombre del archivo de destino guardado en disco y en el almacenamiento (p. ej., app-1.0.msi).'],
          ['winget_id', 'WinGet', 'Identificador exacto del paquete WinGet cuando installer_type es winget.'],
          ['silent_args', 'No', 'Lista de flags de CLI añadidos a los flags del padre (p. ej., ["/S"] o ["ALLUSERS=1"]).'],
          ['replace_silent_args', 'No', 'true = reemplaza por completo los silent_args del padre en lugar de añadirlos.'],
          ['success_exit_codes', 'No', 'Lista de códigos de salida contados como éxito. Los valores por defecto suelen incluir [0, 3010].'],
          ['timeout_seconds', 'No', 'Tiempo máximo de instalación antes de detener el árbol de procesos (p. ej., 600).'],
          ['detection_rule', 'Recomendado', 'Comprueba si la aplicación ya está instalada antes/después de ejecutarla (consulta la tabla siguiente).'],
          ['parameters', 'No', 'Campos editables por el usuario que se muestran en el modal de despliegue (key, label, default, required, options, arg_format, omit_if_empty).'],
          ['exclude_parameters', 'No', 'Lista de claves de parámetros del padre que se ocultan/eliminan al extender otra plantilla.'],
          ['upstream', 'Opcional', 'Reglas para la detección automática de la última versión y la construcción de URLs fijas (se infieren automáticamente si se omite).'],
        ],
      },
      {
        title: 'Tipos de regla de detección (detection_rule)',
        headers: ['type', 'Campos obligatorios', 'Cómo comprueba la instalación'],
        rows: [
          ['registry_uninstall', 'display_name_contains (opcional: exact_version)', 'Busca entradas de registro de desinstalación de Windows de 64 y 32 bits que coincidan con la subcadena DisplayName (el más común).'],
          ['msi_product_code', 'product_code (p. ej., "{GUID}")', 'Comprueba un ProductCode GUID concreto de Windows Installer.'],
          ['file_exists', 'file_path (p. ej., "C:\\\\Program Files\\\\App\\\\app.exe")', 'Comprueba si existe en disco un ejecutable o archivo marcador concreto.'],
        ],
      },
      {
        title: 'Proveedores de detección de versiones del origen externo (upstream.provider)',
        headers: ['provider', 'Campos clave', 'Ideal para'],
        rows: [
          ['github_release', 'repo ("owner/name"), asset_pattern (glob), tag_prefix opcional', 'Aplicaciones alojadas en GitHub Releases (p. ej., *.msi o *-x64.exe).'],
          ['web_regex', 'check_url, version_regex (grupo de captura 1), download_url_template, filename_template', 'Páginas de descarga de proveedores o listados de directorio (como páginas índice de Zabbix o Apache).'],
          ['json_api', 'check_url, json_path, url_json_path opcional, download_url_template', 'Proveedores que exponen un endpoint JSON de versiones (p. ej., releases.0.version).'],
          ['winget', '(usa winget_id)', 'Paquetes rastreados en el catálogo WinGet de Microsoft.'],
          ['auto_url', 'check_url (o inferido de download_url)', 'Inferencia automática cuando no se proporciona un bloque upstream explícito.'],
        ],
      },
      {
        title: 'Macros disponibles en parámetros, URL y nombres de archivo',
        headers: ['Macro', 'Dónde usarla', 'Se reemplaza con'],
        rows: [
          ['{{device.hostname}}', 'Valores por defecto de parámetros / args', 'Nombre de host del equipo del endpoint (único por dispositivo).'],
          ['{{device.id}}', 'Valores por defecto de parámetros / args', 'ID único del agente registrado.'],
          ['{{device.os}} / {{device.arch}}', 'Valores por defecto de parámetros / args', 'SO del endpoint y arquitectura de CPU (p. ej., windows / amd64).'],
          ['{{device.org_id}} / {{device.org_name}}', 'Valores por defecto de parámetros / args', 'ID o nombre de la organización del cliente.'],
          ['{{device.groups}} / {{device.org_groups}}', 'Valores por defecto de parámetros / args', 'Pertenencias del endpoint a grupos.'],
          ['{{value}}', 'arg_format del parámetro', 'El valor introducido por el operador (o el valor por defecto resuelto).'],
          ['{{version}}', 'Plantillas de URL/filename del upstream', 'Cadena de versión detectada (p. ej., 7.0.32).'],
          ['{{version_major_minor}}', 'Plantillas de URL/filename del upstream', 'Solo la parte mayor.minor (p. ej., 7.0).'],
          ['{{version_compact}}', 'Plantillas de URL/filename del upstream', 'Dígitos sin puntos (p. ej., 7032).'],
          ['{{version_underscores}}', 'Plantillas de URL/filename del upstream', 'Puntos reemplazados por guiones bajos (p. ej., 7_0_32).'],
        ],
      },
    ],
    examples: [
      {
        title: 'msi — Windows Installer (.msi)',
        description:
          'Instalación silenciosa con msiexec.exe, códigos de salida [0, 3010] y parámetro INSTALLDIR heredado. La URL de GitHub infiere automáticamente las comprobaciones de origen externo.',
        code: `slug: acme-msi-app
extends: msi
name: Acme MSI App
version: "2.4.0"
category: Utilities
description: Standard Windows Installer package executed silently via msiexec.
download_url: https://github.com/acme/acme-msi/releases/download/v2.4.0/acme-2.4.0-x64.msi
filename: acme-2.4.0-x64.msi
silent_args:
  - ALLUSERS=1
detection_rule:
  type: registry_uninstall
  display_name_contains: Acme MSI App`,
      },
      {
        title: 'msi (parameterized) — Zabbix Agent 2 + {{device.hostname}} y web_regex',
        description:
          'Pide al operador SERVER en el modal de despliegue, usa por defecto HOSTNAME el nombre real de cada equipo, omite los flags opcionales vacíos y detecta actualizaciones desde un directorio HTML.',
        code: `slug: custom-zabbix-agent
extends: msi
name: Custom Zabbix Agent 2
version: "7.0.32"
category: Monitoring
description: Zabbix Agent 2 pre-configured for active checks.
download_url: https://cdn.zabbix.com/zabbix/binaries/stable/7.0/7.0.32/zabbix_agent2-7.0.32-windows-amd64-openssl.msi
filename: zabbix_agent2-7.0.32-windows-amd64-openssl.msi

upstream:
  provider: web_regex
  check_url: https://cdn.zabbix.com/zabbix/binaries/stable/7.0/
  version_regex: 'href="(\\d+\\.\\d+\\.\\d+)/"'
  download_url_template: https://cdn.zabbix.com/zabbix/binaries/stable/{{version_major_minor}}/{{version}}/zabbix_agent2-{{version}}-windows-amd64-openssl.msi
  filename_template: zabbix_agent2-{{version}}-windows-amd64-openssl.msi

detection_rule:
  type: registry_uninstall
  display_name_contains: Zabbix Agent 2

parameters:
  - key: SERVER
    label: Zabbix Server / Proxy
    default: ""
    required: true
    arg_format: "SERVER={{value}}"
  - key: HOSTNAME
    label: Endpoint Hostname
    default: "{{device.hostname}}"
    required: true
    arg_format: "HOSTNAME={{value}}"
  - key: TLSPSKIDENTITY
    label: Optional TLS PSK Identity
    default: ""
    omit_if_empty: true
    arg_format: "TLSPSKIDENTITY={{value}}"`,
      },
      {
        title: 'innosetup — Inno Setup (.exe)',
        description:
          'Hereda /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- más los parámetros DIR, GROUP, MERGETASKS y COMPONENTS.',
        code: `slug: custom-inno-app
extends: innosetup
name: Custom Inno Setup App
version: "3.1.2"
category: Productivity
description: Unattended Inno Setup installer with overridden flags.
download_url: https://downloads.example.com/inno-app-3.1.2.exe
filename: inno-app-3.1.2.exe
replace_silent_args: true
silent_args:
  - /VERYSILENT
  - /NORESTART
  - /MERGETASKS=!desktopicon
exclude_parameters:
  - GROUP
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Inno Setup App`,
      },
      {
        title: 'nsis — Nullsoft Scriptable Install System (.exe)',
        description:
          'Usa el conmutador silencioso /S sensible a mayúsculas y el parámetro de directorio /D= final opcional sin comillas.',
        code: `slug: custom-nsis-app
extends: nsis
name: Custom NSIS App
version: "1.8.0"
category: Utilities
description: Silent NSIS installer using /S.
download_url: https://downloads.example.com/nsis-app-1.8.0.exe
filename: nsis-app-1.8.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom NSIS App`,
      },
      {
        title: 'wix — WiX Toolset Burn Bundle (.exe)',
        description:
          'Usa /install /quiet /norestart con códigos de salida [0, 3010, 1641] y hereda INSTALLFOLDER, LOG_FILE y EXTRA_ARGS.',
        code: `slug: custom-wix-bundle
extends: wix
name: Custom WiX Burn Bundle
version: "4.0.1"
category: Utilities
description: WiX Burn bootstrapper wrapping nested MSI/EXE components.
download_url: https://downloads.example.com/wix-bundle-4.0.1.exe
filename: wix-bundle-4.0.1.exe
timeout_seconds: 900
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom WiX Burn Bundle`,
      },
      {
        title: 'msix — Paquete MSIX / MSIXBundle (.msix)',
        description:
          'Suministrado para toda la máquina mediante Add-AppxProvisionedPackage (o por usuario cuando PROVISION_ALL_USERS es false).',
        code: `slug: custom-msix-app
extends: msix
name: Custom MSIX App
version: "2.0.5"
category: Productivity
description: Modern containerized .msixbundle provisioned for all users.
download_url: https://downloads.example.com/app-2.0.5.msixbundle
filename: app-2.0.5.msixbundle
detection_rule:
  type: file_exists
  file_path: 'C:\\Program Files\\WindowsApps\\Acme.CustomApp_2.0.5.0_x64__abc123\\app.exe'`,
      },
      {
        title: 'winget — Windows Package Manager (alcance de equipo)',
        description:
          'Instala en silencio mediante winget.exe con --scope machine. No requiere download_url: solo especifica winget_id.',
        code: `slug: winget-vlc
extends: winget
name: VLC Media Player (WinGet)
version: "latest"
category: Media
description: Machine-wide VLC installation managed through WinGet.
winget_id: VideoLAN.VLC
detection_rule:
  type: registry_uninstall
  display_name_contains: VLC media player`,
      },
      {
        title: 'zip — Archivo ZIP portátil o con script (.zip)',
        description:
          'Extrae el archivo de forma segura en el endpoint y ejecuta automáticamente install.ps1 si está incluido en la raíz del archivo.',
        code: `slug: portable-cli-tools
extends: zip
name: Portable CLI Toolkit
version: "1.2.0"
category: Utilities
description: Extracts tools archive and executes install.ps1 hook.
download_url: https://downloads.example.com/cli-toolkit-1.2.0.zip
filename: cli-toolkit-1.2.0.zip
detection_rule:
  type: file_exists
  file_path: 'C:\\ProgramData\\Toolkit\\tool.exe'`,
      },
      {
        title: 'electron-builder — Electron Builder / Forge (.exe)',
        description:
          'Por defecto /S y /allusers para un despliegue en toda la máquina (o despeja SCOPE para configuraciones de Squirrel.Windows).',
        code: `slug: custom-electron-app
extends: electron-builder
name: Custom Electron App
version: "5.2.0"
category: Collaboration
description: Electron NSIS setup deployed machine-wide.
download_url: https://github.com/acme/electron-app/releases/download/v5.2.0/App-Setup-5.2.0.exe
filename: App-Setup-5.2.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Electron App`,
      },
      {
        title: 'tauri — Bundler de Tauri v2 (.exe)',
        description:
          'Instalador de Tauri con base NSIS que usa /S y una ruta de instalación /D= final opcional sin comillas.',
        code: `slug: custom-tauri-app
extends: tauri
name: Custom Tauri App
version: "1.4.0"
category: Utilities
description: Lightweight Tauri v2 Windows NSIS installer.
download_url: https://github.com/acme/tauri-app/releases/download/v1.4.0/App_1.4.0_x64-setup.exe
filename: App_1.4.0_x64-setup.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Tauri App`,
      },
      {
        title: 'velopack — Instalación de Velopack (.exe)',
        description:
          'Instalación de Velopack (sucesor de Squirrel) sin cabecera usando --silent con parámetros opcionales --installTo y --log.',
        code: `slug: custom-velopack-app
extends: velopack
name: Custom Velopack App
version: "3.0.0"
category: Productivity
description: Velopack installer deployed silently with custom log path.
download_url: https://downloads.example.com/App-win-Setup.exe
filename: App-win-Setup.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Velopack App`,
      },
      {
        title: 'advanced-installer — Advanced Installer (.exe)',
        description:
          'Pasa /exenoui /qn /norestart para silenciar tanto el bootstrapper EXE como el motor MSI interno.',
        code: `slug: custom-advinst-app
extends: advanced-installer
name: Custom Advanced Installer App
version: "6.1.0"
category: Utilities
description: Advanced Installer bootstrapper installed per-machine.
download_url: https://downloads.example.com/advinst-6.1.0.exe
filename: advinst-6.1.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Advanced Installer App`,
      },
      {
        title: 'installshield — Instalación de InstallShield (.exe)',
        description:
          'Usa /s con /v"/qn /norestart" para instalaciones con MSI incrustado, o /f1 setup.iss para instalaciones heredadas de InstallShield con InstallScript.',
        code: `slug: custom-installshield-app
extends: installshield
name: Custom InstallShield App
version: "2026.1"
category: Enterprise
description: InstallShield EXE setup with embedded MSI flags.
download_url: https://downloads.example.com/is-setup-2026.1.exe
filename: is-setup-2026.1.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallShield App`,
      },
      {
        title: 'install4j — install4j de ej-technologies (.exe)',
        description:
          'Instalación desatendida de escritorio/servidor Java usando -q -overwrite con archivo de respuestas -dir y -varfile opcionales.',
        code: `slug: custom-install4j-app
extends: install4j
name: Custom install4j App
version: "4.5.0"
category: Development
description: Java application packaged with install4j.
download_url: https://downloads.example.com/app-windows-x64-4.5.0.exe
filename: app-windows-x64-4.5.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom install4j App`,
      },
      {
        title: 'installaware — Instalación de InstallAware (.exe)',
        description:
          'Instalación silenciosa de InstallAware usando /s con TARGETDIR opcional, archivo de registro /l= y propiedades extra de instalación.',
        code: `slug: custom-installaware-app
extends: installaware
name: Custom InstallAware App
version: "8.0.2"
category: Enterprise
description: InstallAware unattended setup with machine-wide target.
download_url: https://downloads.example.com/ia-setup-8.0.2.exe
filename: ia-setup-8.0.2.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallAware App`,
      },
      {
        title: 'installbuilder — VMware / BitRock InstallBuilder (.exe)',
        description:
          'Se ejecuta completamente sin cabecera usando --mode unattended --unattendedmodeui none con --prefix y --optionfile opcionales.',
        code: `slug: custom-installbuilder-app
extends: installbuilder
name: Custom InstallBuilder App
version: "2.9.0"
category: Development
description: Cross-platform BitRock InstallBuilder setup.
download_url: https://downloads.example.com/ib-windows-x64-2.9.0.exe
filename: ib-windows-x64-2.9.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom InstallBuilder App`,
      },
      {
        title: 'izpack — Instalador Java JAR de IzPack (.jar)',
        description:
          'Se ejecuta sin cabecera mediante java -jar usando -options-system (o script de respuestas XML -auto). Requiere Java en el endpoint.',
        code: `slug: custom-izpack-app
extends: izpack
name: Custom IzPack App
version: "1.6.0"
category: Development
description: Java JAR installer deployed headless via IzPack.
download_url: https://downloads.example.com/app-installer-1.6.0.jar
filename: app-installer-1.6.0.jar
detection_rule:
  type: file_exists
  file_path: 'C:\\Program Files\\IzPackApp\\bin\\app.jar'`,
      },
      {
        title: 'jpackage — Empaquetador nativo de Java JDK (.exe)',
        description:
          'EXE nativo de Windows con base WiX creado por jpackage del JDK, que se ejecuta con /quiet /norestart.',
        code: `slug: custom-jpackage-app
extends: jpackage
name: Custom jpackage App
version: "17.0.4"
category: Development
description: Native Windows EXE produced by JDK jpackage.
download_url: https://downloads.example.com/jpkg-app-17.0.4.exe
filename: jpkg-app-17.0.4.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom jpackage App`,
      },
      {
        title: 'clickonce — Microsoft ClickOnce (.application / setup.exe)',
        description:
          'Despliegue .NET ClickOnce por usuario mediante dfshim.dll o bootstrapper; por defecto RUN_AS vale active_user.',
        code: `slug: custom-clickonce-app
extends: clickonce
name: Custom ClickOnce App
version: "1.3.0"
category: Line of Business
description: Per-user .NET ClickOnce bootstrapper setup.
download_url: https://downloads.example.com/clickonce-setup.exe
filename: clickonce-setup.exe
detection_rule:
  type: file_exists
  file_path: 'C:\\ProgramData\\ClickOnceMarker\\installed.flag'`,
      },
      {
        title: 'cpack — Instalador NSIS de CMake CPack (.exe)',
        description:
          'Instalación del generador NSIS de CMake CPack para Windows usando /S y el directorio /D= final sin comillas.',
        code: `slug: custom-cpack-app
extends: cpack
name: Custom CPack App
version: "0.9.5"
category: Utilities
description: CMake CPack Windows setup using NSIS silent flags.
download_url: https://downloads.example.com/cpack-app-0.9.5-win64.exe
filename: cpack-app-0.9.5-win64.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom CPack App`,
      },
      {
        title: 'qt-ifw — Qt Installer Framework 4.x+ (.exe)',
        description:
          'Instalador de Qt IFW sin cabecera usando --accept-licenses --default-answer --confirm-command install.',
        code: `slug: custom-qtifw-app
extends: qt-ifw
name: Custom Qt IFW App
version: "4.7.0"
category: Development
description: Qt Installer Framework setup with unattended flags.
download_url: https://downloads.example.com/qtapp-online-4.7.0.exe
filename: qtapp-online-4.7.0.exe
detection_rule:
  type: registry_uninstall
  display_name_contains: Custom Qt IFW App`,
      },
    ],
    troubleshooting: [
      {
        problem: 'El botón Guardar aparece atenuado / deshabilitado.',
        fix: 'Estás viendo una plantilla integrada (solo lectura). Haz clic en Nueva plantilla YAML y usa tu propio slug único para guardar una versión personalizada.',
      },
      {
        problem: 'La validación falla por el formato del slug.',
        fix: 'Los slugs deben contener solo letras en minúsculas, dígitos, guiones o guiones bajos (sin espacios, mayúsculas ni barras) y empezar con una letra o un dígito.',
      },
      {
        problem: 'Comprobar origen reporta un aviso o no puede emparejar un recurso.',
        fix: 'Verifica que asset_pattern use un glob válido (como *-x64.msi) y que web_regex tenga exactamente un grupo de captura (...) alrededor del número de versión.',
      },
      {
        problem: 'El YAML falla al analizarse tras editar comillas o barras invertidas.',
        fix: 'En cadenas YAML entre comillas dobles, escapa las barras invertidas de Windows (\\\\) o entrecomilla las rutas con comillas simples (\'C:\\Program Files\\App\\app.exe\'). Haz clic siempre en Validar antes de guardar.',
      },
    ],
    tips: [
      'Aunque omitas por completo el bloque upstream, el servidor intenta inferir automáticamente la detección de actualizaciones desde URLs de releases de GitHub, IDs de WinGet o números de versión incrustados en download_url.',
      'Después de escribir una plantilla personalizada con {{device.hostname}}, despliégala en dos endpoints a la vez: cada máquina resuelve automáticamente su propio nombre de host.',
    ],
  },
  {
    id: 'admx',
    group: 'automation',
    title: 'Plantillas ADMX',
    purpose:
      'Explora, configura, previsualiza y aplica ajustes auténticos de políticas de grupo (.admx/.adml) del navegador o de proveedores personalizados en cualquier equipo registrado, incluso máquinas autónomas o en grupo de trabajo sin Active Directory. El endurecimiento de seguridad de Windows vive en la sección dedicada de Líneas Base de Seguridad.',
    procedures: [
      {
        title: 'Crear una política usando un paquete ADMX integrado',
        steps: [
          'Abre la pestaña Creador de políticas ADMX.',
          'Elige un paquete de plantillas (Línea base común del navegador, Google Chrome, Microsoft Edge, Mozilla Firefox, Brave o una plantilla personalizada de proveedor importada). El endurecimiento de Windows se configura en la sección Líneas Base de Seguridad; para gestionar aquí el ADMX oficial de la Línea Base de Seguridad de Windows de Microsoft, impórtalo desde Microsoft como plantilla personalizada.',
          'Usa Filtrar políticas para buscar por nombre de ajuste o categoría.',
          'Activa o desactiva ajustes individuales y rellena las entradas solicitadas (cuadros de texto, menús desplegables, listas o números).',
          'Haz clic en Vista previa para revisar las entradas exactas del Registro de Windows que se aplicarán (y opcionalmente exporta un archivo .reg).',
        ],
      },
      {
        title: 'Importar una plantilla ADMX / ADML personalizada de un proveedor',
        steps: [
          'Haz clic en Importar plantilla ADMX / ADML personalizada.',
          'Introduce un Slug, un Nombre visible y un Proveedor.',
          'Pega el contenido XML del ADMX y (recomendado) el archivo de cadenas XML del ADML correspondiente para que las etiquetas legibles por humanos y el texto de ayuda se muestren correctamente.',
          'Guarda: tu paquete personalizado queda seleccionable de inmediato en el Creador de políticas ADMX.',
        ],
      },
      {
        title: 'Guardar, desplegar y verificar el cumplimiento',
        steps: [
          'Introduce un Nombre de política y guarda tus selecciones configuradas para que aparezcan en Políticas guardadas.',
          'Elige un Destino de despliegue (Endpoints seleccionados, Organización o Grupo) y despliega.',
          'Abre la pestaña Despliegues para verificar los recuentos de ajustes Aplicados vs. Fallidos en cada equipo objetivo.',
        ],
      },
    ],
    tips: [
      'Las políticas con alcance de usuario se aplican automáticamente al perfil de Windows con sesión iniciada actualmente, aunque el agente se ejecute como servicio de sistema en segundo plano.',
    ],
  },
  {
    id: 'registry',
    group: 'automation',
    title: 'Editor de Registro',
    purpose:
      'Crea conjuntos de cambios del Registro de Windows repetibles y auditables, o importa un archivo .reg existente de Windows, y publícalos de forma segura en toda tu flota.',
    procedures: [
      {
        title: 'Construir operaciones de registro manualmente',
        steps: [
          'Abre la pestaña Creador de operaciones.',
          'Para cada operación, elige Acción (Set o Delete), Colmena (HKLM, HKCU, HKCR o HKU), Ruta de clave, Nombre del valor, Tipo (REG_SZ, REG_EXPAND_SZ, REG_DWORD, REG_QWORD, REG_MULTI_SZ, REG_BINARY) y Datos.',
          'Usa la opción WOW64 de 32 bits solo cuando edites claves en rutas heredadas de aplicaciones de 32 bits.',
          'Añade todas las operaciones que necesites y revisa la vista previa antes de guardar.',
        ],
      },
      {
        title: 'Importar un archivo .reg existente de Windows',
        steps: [
          'Haz clic en Importar archivo .reg para abrir el modal Importar archivo .reg de Windows.',
          'Pega el contenido de un archivo .reg exportado estándar en Contenido del archivo .reg e importa.',
          'Revisa con cuidado cada entrada analizada en el Creador de operaciones antes de desplegar.',
        ],
      },
      {
        title: 'Guardar y desplegar políticas de registro',
        steps: [
          'Introduce un Nombre de política y guarda en Políticas guardadas.',
          'Elige tu Destino (Endpoints seleccionados, Organización o Grupo) y despliega.',
          'Consulta la pestaña Despliegues para confirmar los recuentos Aplicados / Fallidos en cada dispositivo.',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'Una aplicación heredada de 32 bits no recogió un valor de HKLM.',
        fix: 'Comprueba si la aplicación lee de WOW6432Node y activa la opción WOW64 de 32 bits en esa operación.',
      },
    ],
    tips: [
      'Comprueba siempre dos veces las operaciones Eliminar contra un único endpoint piloto antes de publicarlas en una organización entera.',
    ],
  },
  {
    id: 'baselines',
    group: 'security',
    title: 'Líneas Base de Seguridad',
    purpose:
      'Aplica endurecimiento de Windows alineado con el sector (Línea Base de Seguridad de Windows de Microsoft: 61 políticas en 10 dominios) con preajustes de un solo clic y vista previa completa antes de tocar una sola máquina.',
    procedures: [
      {
        title: 'Empezar desde un preajuste y ajustar los ajustes',
        steps: [
          'Abre la pestaña Config. de líneas base.',
          'Elige un preajuste (por ejemplo Workstation, Server o Strict) como punto de partida.',
          'Expande los dominios individuales y ajusta cualquier ajuste donde una aplicación del cliente requiera una excepción.',
        ],
      },
      {
        title: 'Compilar y previsualizar antes del despliegue',
        steps: [
          'Haz clic en Compilar / Vista previa para generar el archivo .reg completo que representa cada ajuste de tu línea base.',
          'Revisa la salida con cuidado para confirmar que no hay restricciones inesperadas.',
        ],
      },
      {
        title: 'Guardar y desplegar por fases',
        steps: [
          'Asigna a la línea base un Nombre de política de línea base y guárdala en Líneas base guardadas.',
          'Despliega primero en un único equipo piloto o un pequeño grupo de prueba, confirma la estabilidad en Despliegues y después extiéndela al resto de la organización.',
        ],
      },
    ],
    tips: [
      'Las reglas de endurecimiento estrictas (como desactivar TLS/SMB heredados o funciones de scripting) pueden romper software antiguo: las pruebas piloto detectan los problemas de inmediato.',
    ],
  },
  {
    id: 'updates',
    group: 'security',
    title: 'Actualizaciones de Windows',
    purpose:
      'Sigue el cumplimiento de parches de Windows en toda tu flota, inspecciona las KB individuales faltantes y el historial de actualizaciones por equipo, y publica actualizaciones dirigidas con control opcional de reinicio automático.',
    procedures: [
      {
        title: 'Revisar el cumplimiento de la flota y analizar equipos',
        steps: [
          'Abre la pestaña Conformidad para ver el estado de Conformidad de cada host, los recuentos Pendientes (Seguridad / Críticas / Total), la salud del Servicio WUA y la fecha del Último análisis.',
          'Haz clic en Analizar flota para lanzar un nuevo análisis de Windows Update en los endpoints en línea.',
          'Haz clic en cualquier fila de equipo para abrir su modal de detalles con las Actualizaciones pendientes (con KB, severidad, título y tamaño) e Historial reciente.',
        ],
      },
      {
        title: 'Desplegar actualizaciones de Windows (todas, KB selectivas, opcionales o controladores)',
        steps: [
          'Haz clic en Desplegar actualizaciones en la cabecera superior derecha.',
          'Introduce una Etiqueta del lanzamiento (por ejemplo "Lanzamiento de seguridad dic 2026") y elige el Alcance del destino (Endpoints seleccionados, Organización o Grupo).',
          'Opcionalmente introduce KB separadas por comas en el Filtro opcional de KB (p. ej., KB5034441) para instalar solo parches concretos.',
          'Activa Incluir actualizaciones opcionales e Incluir actualizaciones de controladores solo cuando sea necesario.',
          'Marca Reiniciar automáticamente si es necesario solo si estás dentro de una ventana de mantenimiento aprobada.',
          'Envía y supervisa el progreso en la pestaña Despliegues de lanzamiento (muestra los recuentos Instalados / Fallidos por endpoint).',
        ],
      },
    ],
    troubleshooting: [
      {
        problem: 'Un equipo no puede analizar o muestra el Servicio WUA detenido.',
        fix: 'Abre Diagnóstico en Vivo → Servicios en ese dispositivo y inicia el servicio de Windows Update (wuauserv), después vuelve a analizar.',
      },
    ],
    tips: [
      'Deja sin marcar Reiniciar automáticamente para equipos de oficina activos y servidores durante el horario laboral para evitar caídas inesperadas.',
    ],
  },
  {
    id: 'jitad',
    group: 'security',
    title: 'Active Directory y JIT',
    purpose:
      'Emite cuentas de administrador de Active Directory temporales con caducidad automática para RDP o administración de servidores, eliminando contraseñas privilegiadas compartidas permanentes sin abrir puertos LDAP entrantes.',
    prerequisites: [
      'Al menos un controlador de dominio registrado o un agente de servidor unido al dominio para la organización del cliente.',
    ],
    procedures: [
      {
        title: 'Configurar el conector AD del inquilino (una sola vez por organización)',
        steps: [
          'Abre la pestaña Config. del conector AD del inquilino y elige la Organización.',
          'Selecciona un controlador de dominio / agente conector registrado.',
          'Ejecuta el descubrimiento para rellenar automáticamente el Nombre del dominio de AD, la estructura del dominio y las OU/grupos disponibles.',
          'Define el DN de la OU de cuentas JIT (dónde se colocarán las cuentas temporales), el Prefijo de cuenta, la Acción al caducar (deshabilitar o eliminar) y los interruptores de seguridad: AD JIT activado, Requerir aprobación de cuatro ojos para Tier-0 y Restringir LogonWorkstations.',
          'Guarda la configuración.',
        ],
      },
      {
        title: 'Solicitar una cuenta JIT de AD efímera',
        steps: [
          'Abre la pestaña Sesiones JIT y haz clic en Solicitar sesión JIT de AD.',
          'Selecciona la Organización y el Preajuste de rol de AD (como Remote Desktop Users, Server Operators, DNSAdmins, DHCP Administrators o Domain Admins).',
          'Opcionalmente lista Estaciones de destino (nombres NetBIOS separados por comas) para restringir dónde puede iniciar sesión la cuenta.',
          'Introduce un Ticket / Justificación obligatorio que explique por qué se necesita el acceso y envía la solicitud.',
          'Si la aprobación de cuatro ojos para Tier-0 está activada para ese rol, espera a que un segundo operador apruebe la solicitud en OIDC y Autenticación → Aprobaciones de scripts.',
        ],
      },
      {
        title: 'Revelar, usar y quemar credenciales',
        steps: [
          'Cuando la sesión pase a Activa, haz clic en Revelar para abrir el modal de Credenciales efímeras de JIT AD que muestra la UPN / Nombre de usuario y la Contraseña efímera.',
          'Copia las credenciales de inmediato: se muestran una sola vez y quedan registradas en el Registro de auditoría.',
          'Cuando termines tu tarea antes de tiempo, haz clic en Quemar / Revocar para que la cuenta temporal se desactive o elimine de inmediato. Si no, Active Directory la hace caducar automáticamente al final de la sesión.',
        ],
      },
    ],
    tips: [
      'Nunca compartas contraseñas JIT por chat o correo electrónico: cada sesión queda vinculada al solicitante y a la justificación en el Registro de auditoría.',
    ],
  },
  {
    id: 'secad',
    group: 'security',
    title: 'Seguridad de endpoints y AD',
    purpose:
      'Gestiona cuentas locales autónomas de Windows y contraseñas de LAPS local, audita el cifrado BitLocker y el depósito de claves de recuperación de AD, y administra usuarios, grupos y copias de seguridad de GPO de Active Directory desde una sola página.',
    procedures: [
      {
        title: 'Gestionar usuarios locales y LAPS local',
        steps: [
          'Elige la organización del cliente en el selector de la esquina superior derecha.',
          'Abre la pestaña Usuarios locales y LAPS y haz clic en Analizar en un equipo para actualizar sus cuentas de usuario locales y su pertenencia a Administradores.',
          'Abre el modal de gestión de un host para crear una nueva cuenta local (Nombre de usuario local nuevo + Grupos separados por comas), habilitar/deshabilitar cuentas o restablecer contraseñas.',
          'Configura la política de Cuenta LAPS gestionada de la organización (interruptor Activado, nombre de la cuenta de destino, reglas de rotación).',
          'Haz clic en Rotar para generar y sellar de inmediato una nueva contraseña aleatoria, o en Revelar para una vista única auditada.',
        ],
      },
      {
        title: 'Auditar el cifrado de disco BitLocker y recuperar claves de recuperación',
        steps: [
          'Abre la pestaña BitLocker y depósito. Los dispositivos cifrados muestran una insignia compacta de cifrado junto al nombre de host para que la cobertura destaque de inmediato.',
          'Consulta la columna Desviaciones para centrarte solo en las máquinas que carecen de las protecciones de seguridad esperadas.',
          'Lanza el análisis de BitLocker, activa el cifrado o rota claves de recuperación directamente desde las acciones de la fila.',
          'Haz clic en Sincronizar depósito de AD para traer al depósito las claves de recuperación respaldadas en Active Directory.',
          'Haz clic en Revelar clave de recuperación solo cuando ayudes a desbloquear una unidad: cada revelación queda registrada en el Registro de auditoría.',
        ],
      },
      {
        title: 'Administrar usuarios de Active Directory y copias de seguridad de GPO',
        steps: [
          'Abre la pestaña Directorio de Active Directory y haz clic en Sincronizar para actualizar usuarios, grupos y el estado de las GPO.',
          'Revisa las pertenencias a grupos privilegiados frente a la línea base esperada.',
          'Ejecuta acciones de cuenta (habilitar, deshabilitar, desbloquear o restablecer contraseña) directamente desde la lista de Usuarios.',
          'Descarga copias de seguridad de GPO almacenadas desde la columna Copias de seguridad cuando necesites un archivo o una referencia para rollback.',
        ],
      },
    ],
    tips: [
      'La insignia de cifrado junto a los nombres de host coincide con la insignia mostrada en Monitorización para un escaneo visual rápido.',
      'Los usuarios restringidos por organizaciones permitidas solo pueden ver y gestionar registros de LAPS, BitLocker y AD dentro de sus organizaciones permitidas.',
    ],
  },
  {
    id: 'live',
    group: 'support',
    title: 'Diagnóstico en Vivo',
    purpose:
      'Diagnostica y repara un equipo en línea en tiempo real, sin interrumpir a la persona que está frente a la pantalla, mediante una terminal interactiva, el administrador de tareas, el control de servicios, un explorador de archivos y el escritorio remoto RustDesk.',
    prerequisites: [
      'El equipo de destino debe estar En línea en este momento.',
    ],
    procedures: [
      {
        title: 'Abrir una terminal interactiva (ConPTY)',
        steps: [
          'Elige un equipo en línea en el selector de la parte superior (o lánzalo directamente desde Equipos y Flota).',
          'Permanece en la pestaña Terminal interactiva (ConPTY).',
          'Elige tu shell (PowerShell 5.1, CMD, PowerShell 7 o Bash) y haz clic en Conectar.',
          'Ejecuta comandos de forma interactiva igual que en una ventana de consola local; redimensiona el navegador con libertad sin perder el formato.',
        ],
      },
      {
        title: 'Finalizar aplicaciones bloqueadas o reiniciar servicios',
        steps: [
          'Abre la pestaña Administrador de tareas, busca por nombre de proceso, inspecciona Usuario / Memoria / Hilos y haz clic en Terminar en cualquier proceso bloqueado.',
          'Abre la pestaña Servicios, busca por nombre de servicio, inspecciona Estado y Tipo de inicio, y haz clic en Iniciar, Detener o Reiniciar. (El servicio RMMAgent en sí está protegido para que no puedas bloquearte accidentalmente.)',
        ],
      },
      {
        title: 'Explorar, previsualizar, subir y descargar archivos',
        steps: [
          'Abre la pestaña Explorador de archivos, selecciona una letra de unidad y haz clic en carpetas para navegar.',
          'Previsualiza archivos de texto pequeños de log/configuración dentro de la propia consola, haz clic en Descargar para guardar un archivo localmente, haz clic en Subir para enviar un archivo (hasta 8 MB) o crea una carpeta nueva mediante Nombre de carpeta.',
          'Las rutas de sistema protegidas no se pueden eliminar por error.',
        ],
      },
      {
        title: 'Iniciar una sesión de escritorio remoto RustDesk',
        steps: [
          'Usa el panel de RustDesk en esta página cuando necesites ver la pantalla del usuario.',
          'Genera una sesión de contraseña de un solo uso (OTP) de corta duración.',
          'Haz clic en Iniciar RustDesk para conectar directamente a través del servidor relay autoalojado sin ninguna contraseña permanente.',
          'Al desconectarte, el OTP temporal se purga automáticamente, o haz clic en Purgar de inmediato si terminas antes.',
        ],
      },
    ],
    tips: [
      'Prefiere Terminal, Administrador de tareas, Servicios y Explorador de archivos para correcciones rutinarias: los usuarios siguen trabajando sin ninguna interrupción.',
    ],
  },
  {
    id: 'monitor',
    group: 'support',
    title: 'Monitorización',
    purpose:
      'Revisa en vivo la salud de CPU, RAM y disco, inspecciona el inventario completo de hardware/software (incluido hardware físico profundo en caché de 24 horas), supervisa avisos de postura de seguridad basados en excepciones, clasifica alertas y automatiza correcciones con Reglas de monitorización.',
    procedures: [
      {
        title: 'Inspeccionar el inventario y el hardware profundo de un equipo',
        steps: [
          'Abre la pestaña Inventario de equipos y filtra hosts con Filtrar endpoints.',
          'Fíjate junto a cada nombre de host en la insignia compacta de cifrado que confirma que el cifrado BitLocker / de disco está activado.',
          'Consulta la Postura de seguridad: los valores predeterminados sanos (TPM, UAC, Defender, antivirus en tiempo real, Secure Boot) se ocultan deliberadamente para que solo destaquen las desviaciones.',
          'Haz clic en cualquier fila de equipo para abrir su modal de detalles de 5 pestañas:',
          '• Hardware y seguridad: modelo, número de serie, CPU, SO, rol de dominio, direcciones IP, administradores locales y cualquier aviso de postura.',
          '• Hardware profundo: placa base, fecha de lanzamiento de la BIOS, etiqueta de activo, módulos DIMM de memoria y ranuras vacías, discos físicos y salud SMART, adaptadores de red (puerta de enlace/DNS/DHCP/velocidad de enlace), GPU, monitores EDID, % de desgaste de la batería, impresoras, periféricos USB (VID:PID) y VM locales de Hyper-V.',
          '• Discos: letras de volumen, sistemas de archivos, espacio libre/total y estado de BitLocker por volumen.',
          '• Software: lista con búsqueda de aplicaciones instaladas (Filtrar software).',
          '• Eventos: entradas recientes del Registro de eventos del Sistema y la Aplicación de severidad crítica y error.',
        ],
      },
      {
        title: 'Analizar endpoints de inmediato (actualizar el hardware profundo)',
        steps: [
          'Haz clic en Analizar flota en línea (o Analizar selección (N) si preseleccionaste dispositivos en Equipos y Flota).',
          'Los análisis en segundo plano rutinarios de 6 horas reutilizan los datos de hardware profundo en caché durante 24 horas para no consultar WMI/CIM en exceso; hacer clic en Analizar siempre fuerza una captura nueva inmediata.',
        ],
      },
      {
        title: 'Clasificar alertas',
        steps: [
          'Abre la pestaña Alertas y filtra por Estado o Severidad.',
          'Lee el mensaje de Endpoint y Regla, reconoce una alerta mientras investigas y resuélvela cuando esté corregida (las alertas también se resuelven automáticamente cuando las métricas se recuperan).',
        ],
      },
      {
        title: 'Crear o editar una regla de monitorización con remediación automática',
        steps: [
          'Abre la pestaña Reglas de monitorización y haz clic en Nueva regla de monitorización (o Editar en una regla existente).',
          'Introduce el Nombre de la regla, una Descripción opcional, el Tipo de métrica, el Operador, el Umbral y un Emparejado de destino opcional (para nombre de servicio o filtro de eventos).',
          'Elige la Severidad y opcionalmente restringe la Organización del alcance o el Grupo de equipos del alcance.',
          'En Remediación automática, elige Ninguna, reiniciar un servicio (rellena el Destino de la remediación con el nombre del servicio), ejecutar una corrección de PowerShell (Cuerpo de PowerShell de la remediación) o lanzar un despliegue de paquetes.',
          'Activa la regla (Regla activada) y guarda.',
        ],
      },
    ],
    tips: [
      'Que no haya avisos en la Postura de seguridad es buena señal: significa que el equipo pasa todos los valores predeterminados de las líneas base.',
      'Los números de serie de marcador inventados por el OEM (como "Default string", "To be filled by O.E.M.", "N/A" o todos ceros) se filtran automáticamente.',
    ],
  },
  {
    id: 'jobs',
    group: 'support',
    title: 'Tareas y Actividad',
    purpose:
      'Tu único historial de auditoría y diagnóstico de cada tarea enviada a la flota: scripts, instalaciones de software, actualizaciones, políticas, cambios de registro, análisis de inventario y operaciones de seguridad.',
    procedures: [
      {
        title: 'Buscar y ordenar tareas recientes',
        steps: [
          'Usa el cuadro de búsqueda para filtrar por nombre de host del equipo, tipo de tarea, texto del resumen, estado o ID de la tarea.',
          'Haz clic en cualquier cabecera de columna (Creada, Endpoint, Tipo, Estado, Salida / Duración) para ordenar.',
        ],
      },
      {
        title: 'Inspeccionar registros de salida completos',
        steps: [
          'Haz clic en cualquier fila de tarea para abrir su salida completa stdout/stderr en el panel de Salida de Tareas en Vivo de la parte inferior.',
          'Las ejecuciones completadas reproducen al instante su salida guardada; las ejecuciones activas se conectan en vivo y transmiten actualizaciones hasta terminar.',
        ],
      },
    ],
    tips: [
      'Cuando falle un despliegue de software, una actualización o una línea base, esta página es el lugar más rápido para leer el código de salida exacto y el mensaje stderr del instalador.',
    ],
  },
  {
    id: 'users',
    group: 'config',
    title: 'Gestión de usuarios e informes de auditoría',
    purpose:
      'Crea, edita, habilita, deshabilita y elimina cuentas de operador, delimita el acceso por organización y exporta informes de auditoría ISO/IEC 27001:2022 en formato CSV o PDF con hashes de integridad SHA-256.',
    procedures: [
      {
        title: 'Crear o actualizar un usuario de la consola',
        steps: [
          'Abre Gestión de usuarios y haz clic en Crear usuario local (o Editar en una fila existente).',
          'Define el Correo electrónico, el Nombre visible y el Rol (Admin, Operador o Lector).',
          'Opcionalmente selecciona organizaciones permitidas concretas. Déjalo vacío para conceder acceso en todas las organizaciones.',
          'Proporciona una Contraseña inicial (o restablece la contraseña al editar) y haz clic en Guardar usuario.',
        ],
      },
      {
        title: 'Descargar un informe de auditoría ISO/IEC 27001:2022 (CSV o PDF)',
        steps: [
          'Abre la pestaña Informes de auditoría ISO 27001 dentro de Gestión de usuarios (o haz clic en Auditoría en cualquier fila de usuario para saltar directamente a esa cuenta).',
          'Opcionalmente elige un Usuario a auditar concreto del menú desplegable (captura las acciones realizadas por esa cuenta y los cambios dirigidos a ella), define un Rango de fechas (o preajuste: 24h, 7d, 30d, 90d, Todo el historial) y refina por Organización, Actor, Acción, Tipo de destino o búsqueda de texto libre.',
          'Elige el Idioma del informe (English o Español) y mantén activada la Revisión de derechos de acceso de usuarios (ISO 27001 A.5.18) para revisiones de cumplimiento en PDF.',
          'Haz clic en Descargar PDF (ISO 27001) para un informe formateado en A4 apaisado, Descargar Excel (.xlsx) o Descargar ODF (.ods) para libros con varias hojas (Resumen, Revisión de accesos A.5.18, Eventos de auditoría cronológicos e Integridad y validación), o haz clic en Descargar CSV para ingestión en SIEM/datos sin procesar.',
        ],
      },
    ],
    tips: [
      'Cada informe exportado registra un evento audit.report.export en el registro de auditoría inmutable para la rendición de cuentas ISO/IEC 27001:2022 A.8.15.',
      'Las exportaciones CSV incluyen una BOM UTF-8 para que los acentos se muestren limpiamente en Excel y neutralizan los prefijos de fórmulas de hoja de cálculo.',
    ],
  },
  {
    id: 'auth',
    group: 'config',
    title: 'OIDC y Autenticación',
    purpose:
      'Controla quién puede acceder a la consola, activa el inicio de sesión único (OIDC), exige aprobaciones a dos personas para acciones riesgosas, delimita a los operadores a clientes concretos y audita cada acción sensible.',
    procedures: [
      {
        title: 'Configurar los interruptores globales de seguridad',
        steps: [
          'Abre la pestaña Ajustes y OIDC.',
          'Activa Exigir autenticación y RBAC para salir del Modo abierto y exigir inicio de sesión a todos.',
          'Mantén activado Permitir inicio de sesión local de emergencia (break-glass) para que un Admin local pueda iniciar sesión si el SSO no está disponible.',
          'Activa Requerir aprobación de scripts a dos personas (4 ojos) si los scripts deben esperar la aprobación de un segundo operador.',
        ],
      },
      {
        title: 'Añadir y probar un proveedor OIDC / SSO',
        steps: [
          'Haz clic en Añadir proveedor y rellena el Nombre visible, el Slug, la Issuer URL, el Client ID, el Client Secret y la Redirect URL.',
          'Define el Group Claim (el claim que contiene los nombres de rol/grupo), el Rol por defecto, Grupos de administradores y Grupos de operadores (separados por comas).',
          'Haz clic en Probar descubrimiento para confirmar que la consola puede obtener la configuración de tu proveedor de identidad, después activa Proveedor activado y guarda.',
          'Los proveedores OIDC configurados también impulsan automáticamente el inicio de sesión SSO de RustDesk.',
        ],
      },
      {
        title: 'Gestionar cuentas de operador y delimitación por cliente',
        steps: [
          'Abre la pestaña Usuarios para añadir cuentas locales, desactivar/activar usuarios o ajustar roles (Admin, Operador, Lector).',
          'Asigna organizaciones permitidas cuando un operador o un lector de cliente deba ver solo inquilinos concretos.',
        ],
      },
      {
        title: 'Revisar aprobaciones de scripts y registros de auditoría',
        steps: [
          'Abre Aprobaciones de scripts para filtrar solicitudes pendientes/revisadas. Inspecciona el cuerpo del script, el solicitante y los objetivos, después haz clic en Aprobar o Rechazar.',
          'Abre Registros de auditoría y usa Buscar registros de auditoría para revisar inicios de sesión, aprobaciones, revelaciones de contraseñas/claves de BitLocker y ediciones de configuración.',
        ],
      },
    ],
    tables: [
      {
        title: 'Roles de operador de un vistazo',
        headers: ['Rol', 'Nivel de acceso', 'Usuario típico'],
        rows: [
          ['Admin', 'Acceso completo a ajustes, usuarios, OIDC, aprobaciones y todas las acciones de la flota.', 'Propietarios de la plataforma y administradores principales'],
          ['Operador', 'Scripts, despliegues, actualizaciones, diagnóstico y análisis del día a día (delimitado por organizaciones permitidas si se configura).', 'Técnicos de mesa de ayuda y MSP'],
          ['Lector', 'Visibilidad de solo lectura de paneles, inventario y actividad (delimitado por organizaciones permitidas si se configura).', 'Auditores y partes interesadas del cliente'],
        ],
      },
    ],
    tips: [
      'Prueba siempre un proveedor OIDC nuevo con Probar descubrimiento antes de desactivar el Modo abierto o cambiar los roles por defecto.',
    ],
  },
  {
    id: 'settings',
    group: 'config',
    title: 'Ajustes de consola y servidor',
    purpose:
      'Personaliza el tema y el idioma de la pantalla, obtén tokens de registro y el certificado de la CA raíz, descarga el MSI de Windows con WiX o los binarios del agente, y configura tu cliente local de RustDesk frente al relay autoalojado.',
    procedures: [
      {
        title: 'Cambiar la apariencia y el idioma de la consola',
        steps: [
          'En Apariencia, elige Carbon g10 Light o Carbon g100 Dark.',
          'Usa el menú desplegable de Idioma para alternar entre English y Español (se guarda automáticamente en tu perfil cuando has iniciado sesión).',
        ],
      },
      {
        title: 'Descargar artefactos de registro e instaladores del agente',
        steps: [
          'En Registro e PKI, copia el token de registro activo o haz clic en Descargar CA raíz (ca.pem).',
          'En Binarios del agente del servidor integrados, descarga el instalador MSI de Windows con WiX (para despliegues estándar de Windows) o los binarios autónomos del agente para Windows/Linux, y compara el prefijo SHA-256 mostrado si vas a verificar la integridad.',
        ],
      },
      {
        title: 'Personalizar la imagen de marca (icono, favicon y colores claro/oscuro)',
        steps: [
          'En Imagen de marca y tema personalizado, haz clic en Subir icono para definir un logotipo personalizado para la cabecera (PNG, SVG sin scripts, ICO, WebP o JPEG de hasta 512 KB). Las vistas previas muestran cómo se ve tanto en superficies Claras como Oscuras.',
          'Haz clic en Subir favicon para reemplazar el icono de la pestaña del navegador (con vista previa junto al cargador).',
          'Elige o escribe valores hexadecimales #RRGGBB para Primario claro / Secundario claro (g10) y Primario oscuro / Secundario oscuro (g100), comprueba la vista previa en vivo de botones/enlaces y haz clic en Guardar colores.',
          'Haz clic en Restablecer valores de Carbon en cualquier momento para restaurar los colores estándar de IBM Carbon v11, o usa Quitar junto a un recurso subido para vaciarlo.',
        ],
      },
      {
        title: 'Configurar tu estación de trabajo de técnico para RustDesk',
        steps: [
          'En Relay RustDesk autoalojado, haz clic en Configurar cliente local de RustDesk para aplicar el host del relay y la clave pública en un solo clic.',
          'Si configuras manualmente, usa Copiar clave (id_ed25519.pub), Copiar (--config string) o Copiar URL (URL del servidor API).',
          'Descarga el MSI de Windows de RustDesk incluido si necesitas instalar el cliente en una estación de trabajo de técnico.',
        ],
      },
    ],
    tips: [
      'Los agentes Windows registrados instalan y configuran automáticamente el MSI secundario de RustDesk incluido para señalar a tu relay autoalojado durante la instalación del agente.',
    ],
  },
];