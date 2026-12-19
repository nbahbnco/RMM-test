import type { TranslationKey } from './en';

export const es: Record<TranslationKey, string> = {
  // Shell & header
  'app.name': 'Consola',
  'app.aria.header': 'Consola RMM',
  'app.aria.sidenav': 'Navegación lateral',
  'app.aria.open_nav': 'Abrir navegación',
  'app.aria.close_nav': 'Cerrar navegación',
  'app.selected_count': '{count} seleccionados',
  'app.clear': 'Limpiar',
  'app.copy_token_title': 'Copiar token de registro: {token}',
  'app.token_copied': 'Token de registro copiado',
  'app.token_label': 'Token de registro',
  'app.sign_in': 'Iniciar sesión',
  'app.open_mode_sign_in': 'Modo abierto · Iniciar sesión',
  'app.sign_out': 'Cerrar sesión',
  'app.theme_to_light': 'Cambiar a Carbon g10 Claro',
  'app.theme_to_dark': 'Cambiar a Carbon g100 Oscuro',
  'app.toggle_drawer': 'Mostrar u ocultar panel de salida en vivo',
  'app.refresh': 'Actualizar datos de la consola',
  'app.switch_language': 'Cambiar idioma ({locale})',
  'app.language_switched': 'Idioma cambiado a {label}',

  // Navigation groups
  'nav.group.fleet': 'Flota y Organizaciones',
  'nav.group.automation': 'Automatización y Políticas',
  'nav.group.security': 'Seguridad y Cumplimiento',
  'nav.group.support': 'Soporte Remoto y Observabilidad',
  'nav.group.config': 'Configuración',

  // Navigation items
  'nav.endpoints': 'Equipos y Flota',
  'nav.orgs': 'Organizaciones y Grupos',
  'nav.scripts': 'Scripts Remotos',
  'nav.apps': 'Software y Despliegues',
  'nav.studio': 'Estudio de Plantillas YAML',
  'nav.admx': 'Plantillas ADMX',
  'nav.registry': 'Editor de Registro',
  'nav.baselines': 'Líneas Base de Seguridad',
  'nav.updates': 'Actualizaciones de Windows',
  'nav.jitad': 'Active Directory y JIT',
  'nav.secad': 'Seguridad de Equipos y AD',
  'nav.live': 'Diagnóstico en Vivo',
  'nav.monitor': 'Inventario y Monitorización',
  'nav.jobs': 'Tareas y Actividad',
  'nav.auth': 'OIDC y Autenticación',
  'nav.settings': 'Ajustes de Consola y Servidor',
  'nav.docs': 'Documentación',

  // Auth modal
  'auth.modal.label': 'Autenticación de Consola RMM',
  'auth.modal.title': 'Iniciar sesión en Consola RMM',
  'auth.modal.failed': 'Error de autenticación',
  'auth.modal.required_fields': 'El correo y la contraseña son obligatorios.',
  'auth.modal.signed_in': 'Sesión iniciada',
  'auth.modal.authenticated_as': 'Autenticado como {email}',
  'auth.modal.login_failed': 'Error al iniciar sesión',
  'auth.modal.oidc_heading': 'Inicio de sesión único (OIDC)',
  'auth.modal.continue_with': 'Continuar con {provider}',
  'auth.modal.email': 'Correo del operador',
  'auth.modal.password': 'Contraseña',
  'auth.modal.cancel': 'Cancelar',
  'auth.modal.signing_in': 'Iniciando sesión…',
  'auth.modal.submit': 'Iniciar sesión',

  // Live output drawer
  'drawer.aria': 'Panel de salida de tareas en vivo',
  'drawer.title': 'Salida de Tareas en Vivo',
  'drawer.empty_hint': 'Selecciona una tarea o ejecuta un script para ver la salida en tiempo real',
  'drawer.clear': 'Limpiar salida',
  'drawer.collapse': 'Contraer panel',
  'drawer.expand': 'Expandir panel',
  'drawer.waiting': 'Esperando salida del equipo…',
  'drawer.no_job': 'Ninguna tarea seleccionada.',
  'drawer.exit_code': 'código {code}',

  // Common actions & labels
  'common.copy': 'Copiar',
  'common.refresh': 'Actualizar',
  'common.save': 'Guardar',
  'common.cancel': 'Cancelar',
  'common.delete': 'Eliminar',
  'common.close': 'Cerrar',
  'common.search': 'Buscar',
  'common.all': 'Todos',
  'common.all_orgs': 'Todas las organizaciones',
  'common.organization': 'Organización',
  'common.status': 'Estado',
  'common.actions': 'Acciones',
  'common.online': 'En línea',
  'common.offline': 'Desconectado',
  'common.hostname': 'Equipo',
  'common.created': 'Creado',
  'common.duration': 'Duración',

  // Canonical status enums (presentation only; wire stays English)
  'enum.status.streaming': 'transmitiendo',
  'enum.status.succeeded': 'completado',
  'enum.status.completed': 'completado',
  'enum.status.installed': 'instalado',
  'enum.status.applied': 'aplicado',
  'enum.status.compliant': 'conforme',
  'enum.status.failed': 'fallido',
  'enum.status.timed_out': 'tiempo agotado',
  'enum.status.error': 'error',
  'enum.status.running': 'en ejecución',
  'enum.status.in_progress': 'en progreso',
  'enum.status.queued': 'en cola',
  'enum.status.pending': 'pendiente',

  // Settings view
  'settings.title': 'Ajustes de Consola y Servidor',
  'settings.subtitle':
    'Apariencia IBM Carbon v11, idioma de consola, resumen de autenticación, PKI de registro y binarios de agente integrados',
  'settings.appearance.title': 'Apariencia e Idioma de Consola',
  'settings.appearance.light': 'Gray 10 (Claro)',
  'settings.appearance.dark': 'Gray 100 (Oscuro)',
  'settings.appearance.language_label': 'Idioma de la consola',
  'settings.appearance.language_helper':
    'Guardado en cookie del navegador y sincronizado con tu perfil al iniciar sesión.',
  'settings.appearance.carbon_title': 'IBM Carbon Design System (@carbon/react)',
  'settings.appearance.carbon_subtitle':
    'Impulsado por componentes oficiales Carbon v11, fuentes IBM Plex autoalojadas y ConPTY con @xterm/xterm.',
  'settings.auth.title': 'Autenticación y Gobernanza',
  'settings.auth.open_btn': 'Abrir OIDC y Autenticación',
  'settings.auth.strict_rbac': 'RBAC estricto activo',
  'settings.auth.open_mode': 'Modo abierto',
  'settings.auth.providers_count': '{count} proveedor(es) OIDC',
  'settings.auth.signed_in_as': 'Sesión iniciada como {email} ({role})',
  'settings.auth.not_signed_in': 'Sin sesión iniciada actualmente.',
  'settings.pki.title': 'PKI del Servidor y Registro',
  'settings.pki.manage_tokens': 'Gestionar tokens',
  'settings.pki.default_token': 'Token de registro activo por defecto',
  'settings.pki.no_token': 'Sin token de registro activo',

  // Endpoints view
  'endpoints.title': 'Equipos y Flota',
  'endpoints.subtitle':
    'Inventario mTLS de agentes en tiempo real, filtrado por organización y operaciones masivas',
  'endpoints.stat.total': 'Equipos totales',
  'endpoints.stat.online': 'En línea',
  'endpoints.stat.offline': 'Desconectados',
  'endpoints.stat.selected': 'Seleccionados',
  'endpoints.search_placeholder': 'Filtrar por nombre, IP, SO, usuario, grupo o etiqueta…',
  'endpoints.filter.all_status': 'Todos los estados',
  'endpoints.action.run_script': 'Ejecutar script en seleccionados',
  'endpoints.action.terminal': 'Terminal en vivo',
  'endpoints.action.classify': 'Clasificar',

  // Jobs view
  'jobs.title': 'Tareas y Actividad',
  'jobs.subtitle': 'Inspecciona tareas firmadas recientes, códigos de salida y flujo stdout/stderr en vivo',
  'jobs.search_placeholder': 'Filtrar por equipo, resumen, tipo o estado…',
  'jobs.col.endpoint': 'Equipo',
  'jobs.col.summary': 'Resumen',
  'jobs.col.kind': 'Tipo',
  'jobs.col.status': 'Estado',
  'jobs.col.exit': 'Salida',
  'jobs.col.duration': 'Duración',
  'jobs.col.created': 'Creado',
  'jobs.action.view_output': 'Ver salida',

  // Organizations & Groups view
  'orgs.title': 'Organizaciones y Grupos',
  'orgs.subtitle':
    'Organizaciones cliente multi-tenant, grupos de equipos y tokens de registro segmentados',

  // Remote Scripting view
  'scripts.title': 'Scripts Remotos',
  'scripts.subtitle':
    'Ejecuta scripts PowerShell, CMD, Bash o Python firmados con Ed25519 en los equipos destino',

  // Live Troubleshooting view
  'live.title': 'Diagnóstico en Vivo',
  'live.subtitle':
    'Terminal interactivo VT100/ConPTY (xterm.js), herramientas Backstage sin interrupción y RustDesk JIT',
  'live.target_endpoint': 'Equipo destino',
  'live.no_endpoints': 'Sin equipos registrados',
  'live.rustdesk_jit': 'Sesión RustDesk JIT',
  'live.rustdesk_rotating': 'Rotando OTP…',
  'live.rustdesk_scrub': 'Invalidar OTP ahora',
  'live.rustdesk_scrubbing': 'Invalidando…',
  'live.rustdesk_copy_otp': 'Copiar OTP',
  'live.rustdesk_copy_key': 'Copiar clave Relay',
  'live.rustdesk_copy_cli': 'Copiar comando CLI',
  'live.rustdesk_configure_client': 'Configurar cliente local',
  'live.rustdesk_launch_direct': 'Abrir directo (Host + Clave + OTP)',
  'live.rustdesk_open_uri': 'Abrir rustdesk://',

  // Remaining 10 views
  'apps.title': 'Software y Despliegues',
  'apps.subtitle':
    'Repositorio de software en SeaweedFS, catálogo integrado, actualizaciones automáticas y seguimiento de despliegues',
  'studio.title': 'Estudio de Plantillas YAML',
  'studio.subtitle':
    'Crea, hereda, valida e instancia plantillas declarativas de instalación de software',
  'admx.title': 'Plantillas de Políticas ADMX',
  'admx.subtitle':
    'Compilador nativo de ADMX/ADML de Windows a registro directo sin depender de GPO en Active Directory',
  'registry.title': 'Editor de Registro y Políticas',
  'registry.subtitle':
    'Operaciones declarativas sobre el Registro de Windows, importación/exportación .reg y aplicación firmada',
  'baselines.title': 'Líneas Base de Seguridad',
  'baselines.subtitle':
    'Perfiles de endurecimiento CIS/Microsoft compilados en operaciones auditables de registro ADMX',
  'updates.title': 'Actualizaciones de Windows y Parches',
  'updates.subtitle':
    'Escaneo nativo WUA COM, panel de cumplimiento, instalación selectiva de KB y control de reinicios',
  'jitad.title': 'Active Directory y Acceso JIT',
  'jitad.subtitle':
    'Cuentas AD efímeras con límite de tiempo para RDP/RPC, aprobación de cuatro ojos Nivel 0 y eliminación automática',
  'secad.title': 'Seguridad de Equipos, LAPS Local y Gestión AD',
  'secad.subtitle':
    'Cuentas locales y bóveda LAPS, cifrado BitLocker con respaldo en AD y operaciones de directorio',
  'monitor.title': 'Inventario y Monitorización',
  'monitor.subtitle':
    'Descubrimiento de hardware/software, telemetría en vivo, reglas de alerta y remediación automática',
  'authgov.title': 'OIDC, RBAC y Gobernanza',
  'authgov.subtitle':
    'Proveedores OIDC/SSO, cuentas locales de emergencia, aprobaciones dobles de scripts y auditoría inmutable',
  'docs.title': 'Documentación de la Consola',
  'docs.subtitle':
    'Cómo funciona cada pestaña, subpestaña, control de seguridad y módulo API/agente en la consola RMM',
  'docs.global_chrome.title': 'Interfaz Global y Límites de Confianza',
};
