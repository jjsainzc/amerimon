import { TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { AllstarlinkComponent } from './allstarlink.component';
import { environment } from '../../core/environment';
import { vi } from 'vitest';
import { signal, WritableSignal } from '@angular/core';
import { AuthService } from '../../core/services/auth.service';
import { TranslatePipe } from '../../core/pipes/translate.pipe';
import { TranslationService } from '../../core/services/translation.service';
import { NoticePreferencesService } from '../../core/services/notice-preferences.service';
import { SiteSettingsService } from '../../core/services/site-settings.service';
import spanish from '../../../../public/assets/i18n/es.json';

const nodesUrl = `${environment.apiUrl}/allstarlink/nodes`;
const tablas = ['616265', '700001'].map(nodo_local => ({
  nodo_local, servidor_conectado: false, nodos_disponibles: []
}));

class FakeActivityWebSocket {
  static readonly OPEN = 1;
  static readonly CONNECTING = 0;
  readyState = 0;
  onopen: (() => void) | null = null;
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onclose: (() => void) | null = null;
  static instance: FakeActivityWebSocket | undefined;

  constructor(readonly url: string) {
    FakeActivityWebSocket.instance = this;
  }

  close(): void {
    this.readyState = 3;
    this.onclose?.();
  }

  open(): void {
    this.readyState = FakeActivityWebSocket.OPEN;
    this.onopen?.();
  }

  sendMessage(message: string): void {
    this.onmessage?.({ data: message } as MessageEvent<string>);
  }
}

describe('Allstarlink connection target safety', () => {
  beforeEach(async () => {
    localStorage.clear();
    TestBed.configureTestingModule({
      imports: [ TranslatePipe, AllstarlinkComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: AuthService, useValue: { esAdmin: signal(true) } }
      ]
    });
    const translation = TestBed.inject(TranslationService);
    TestBed.inject(HttpTestingController).expectOne('./assets/i18n/es.json').flush(spanish);
    await translation.loadLanguage('es');
  });

  async function crearMonitor(intervaloMs: number | null = 0) {
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    const component = fixture.componentInstance;
    if (intervaloMs !== null) { component.intervaloMs.set(intervaloMs); }
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({
      status: 'success',
      data: [{ id: 'restart', label: 'Reiniciar', requires_remote_node: false, supports_permanent: false }]
    });
    http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
    http.expectOne(`${nodesUrl}?discovery=true`).flush({
      status: 'success',
      data: {
        nodo_principal: '616262',
        tablas: ['56502', '59201', '616262'].map(nodo_local => ({
          nodo_local, servidor_conectado: true, nodos_disponibles: []
        })),
        resultados: []
      }
    });
    for (const local of ['56502', '59201', '616262']) {
      http.expectOne(`${nodesUrl}?local_node=${local}`).flush(respuestaServidor(local));
    }
    await fixture.whenStable();
    fixture.detectChanges();
    return { fixture, component, http, element: fixture.nativeElement as HTMLElement };
  }

  it('shows the audio window shortcut only for administrators', async () => {
    const { fixture, http, element } = await crearMonitor();
    expect(element.querySelector('[independentWindow="admin/audio"]')).not.toBeNull();
    expect(element.querySelector('[independentWindow="admin/audio"] svg circle')).not.toBeNull();
    expect(element.querySelector('[independentWindow="admin/audio"] svg path')).not.toBeNull();
    const auth = TestBed.inject(AuthService);
    (auth.esAdmin as WritableSignal<boolean>).set(false);
    fixture.changeDetectorRef.markForCheck();
    fixture.detectChanges();
    expect(element.querySelector('[independentWindow="admin/audio"]')).toBeNull();
    fixture.destroy();
    http.verify();
    vi.restoreAllMocks();
  });

  it('shows legacy RPT SIP links as SIP without changing IAXRpt classification', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.nodos.set([
        { nodo_local: '56502', nodo: 'SIP-2601', protocolo: 'iax', categoria: 'sip', informacion: 'IAXRpt SIP-2601', enlace: 'ESTABLISHED' },
        { nodo_local: '56502', nodo: 'HC1LNM', protocolo: 'iax', categoria: 'iax', informacion: 'IAXRpt HC1LNM', enlace: 'ESTABLISHED' }
      ]);
      fixture.detectChanges();
      const rows = [...element.querySelectorAll<HTMLTableRowElement>('tr')]
        .filter(row => row.textContent?.includes('SIP-2601') || row.textContent?.includes('HC1LNM'));
      expect(rows).toHaveLength(2);
      expect(rows[0].querySelector('.allstarlink-columna-protocolo')?.textContent).toContain('SIP');
      expect(rows[0].querySelector('.allstarlink-columna-protocolo')?.textContent).not.toContain('IAXRPT');
      expect(rows[1].querySelector('.allstarlink-columna-protocolo')?.textContent).toContain('IAXRPT');
      expect(rows[0].querySelector('.allstarlink-desconectar')).not.toBeNull();
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('uses the administrator initial refresh interval unless a user chooses another mode', async () => {
    const settings = TestBed.inject(SiteSettingsService);
    settings.settings.set({
      ...settings.settings(), allstarlink_refresh_interval_ms: 60_000,
    });
    settings.settingsLoaded.set(true);
    const { fixture, component, http } = await crearMonitor();
    expect(component.intervaloMs()).toBe(60_000);
    component.cambiarIntervalo('0');
    settings.settings.set({ ...settings.settings(), allstarlink_refresh_interval_ms: -1 });
    expect(component.intervaloMs()).toBe(0);
    http.verify();
    fixture.destroy();
  });

  it('skips only a suppressed connection confirmation while still displaying backend errors', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      const preferences = TestBed.inject(NoticePreferencesService);
      preferences.hide('confirm.asterisk.connect');
      preferences.hide('notice.asterisk.connected');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      expect(component.confirmacionPendiente()).toBeNull();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      request.flush({ message: 'Connection failed' }, { status: 502, statusText: 'Bad Gateway' });
      fixture.detectChanges();
      expect(component.resultadoPopup()?.error).toBe(true);
      expect(fixture.nativeElement.querySelector('.allstarlink-resultado')?.textContent).toContain('Connection failed');
      expect(fixture.nativeElement.querySelector('.allstarlink-resultado input[type="checkbox"]')).toBeNull();
      component.cerrarPopup();
      component.desconectar('616262', '1964');
      expect(component.confirmacionPendiente()).not.toBeNull();
      component.cancelarConfirmacion();
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it.each([
    ['connect', false], ['connect', true],
    ['disconnect', false], ['disconnect', true],
  ] as const)('preserves the %s result preference when already hidden is %s', async (action, hidden) => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      const preferences = TestBed.inject(NoticePreferencesService);
      const noticeKey = action === 'connect' ? 'notice.asterisk.connected' : 'notice.asterisk.disconnected';
      if (hidden) { preferences.hide(noticeKey); }
      if (action === 'connect') {
        component.nodoRemotoConexion.set('46818');
        component.conectarNodo();
      } else {
        component.desconectar('616262', '1964');
      }
      component.confirmarAccion();
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({
        status: 'success', data: { command: action, lines: ['OK'] }
      });
      fixture.detectChanges();
      if (hidden) {
        expect(component.resultadoPopup()).toBeNull();
      } else {
        const checkbox = element.querySelector<HTMLInputElement>('.allstarlink-resultado input[type="checkbox"]');
        expect(checkbox).not.toBeNull();
        checkbox!.checked = true;
        checkbox!.dispatchEvent(new Event('change'));
        expect(preferences.isHidden(noticeKey)).toBe(true);
        expect(component.resultadoPopup()).toBeNull();
      }
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('expands only the confirmed connection server and leaves cancelled connections collapsed', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.alternarTodasLasTablas();
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      component.cancelarConfirmacion();
      expect(component.tablaContraida('56502')).toBe(true);
      http.expectNone(request => request.method === 'POST');

      component.conectarNodo();
      component.nodoLocal.set('59201');
      component.confirmarAccion();
      fixture.detectChanges();
      expect(component.tablaContraida('56502')).toBe(false);
      expect(component.tablaContraida('59201')).toBe(true);
      expect(component.tablaContraida('616262')).toBe(true);
      const grupo = element.querySelector('[aria-label="Conexiones del nodo remoto 56502"]')!;
      expect(grupo.querySelector('.allstarlink-tabla-scroll')?.textContent).toContain('46818');
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({ status: 'error', message: 'Rejected' });
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('renders the connecting row before the response even with another server and callsign filtered', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.servidorSeleccionado.set('59201');
      component.filtroBusqueda.set('HC1LNM');
      component.alternarTodasLasTablas();
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      await fixture.whenStable();
      element.querySelector<HTMLButtonElement>('.allstarlink-popup .allstarlink-ejecutar')!.click();
      await fixture.whenStable();

      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      const row = element.querySelector<HTMLTableRowElement>('.allstarlink-conexion-pendiente');
      expect(row?.querySelector('.allstarlink-columna-nodo')?.textContent?.trim()).toBe('46818');
      expect(row?.querySelector('.allstarlink-columna-enlace')?.textContent?.trim()).toBe(spanish.ALLSTAR_CONNECTING);
      expect(row?.getAttribute('aria-busy')).toBe('true');
      expect(component.servidorSeleccionado()).toBe('59201');
      expect(component.filtroBusqueda()).toBe('HC1LNM');

      request.flush({ status: 'error', message: 'No se pudo conectar' });
      await fixture.whenStable();
      expect(element.querySelector('.allstarlink-conexion-pendiente')).toBeNull();
      expect(element.querySelector('.allstarlink-resultado')?.textContent).toContain('No se pudo conectar');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('expands matching servers during search without expanding unrelated tables or clearing their state', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.nodos.set([
        { nodo_local: '56502', nodo: '46818', protocolo: 'iax', callsign: 'HC1LNM' },
        { nodo_local: '59201', nodo: '46818', protocolo: 'iax', callsign: 'HC1LNM' },
        { nodo_local: '616262', nodo: '1964', protocolo: 'iax' }
      ]);
      component.alternarTodasLasTablas();
      fixture.detectChanges();
      const search = element.querySelector<HTMLInputElement>('input[type="search"]')!;
      search.value = '46818';
      search.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      expect(component.tablaContraida('56502')).toBe(false);
      expect(component.tablaContraida('59201')).toBe(false);
      expect(component.tablaContraida('616262')).toBe(true);
      expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(2);

      search.value = 'missing';
      search.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(0);
      expect(component.tablaContraida('616262')).toBe(true);
      search.value = '';
      search.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(2);
      expect(component.tablaContraida('616262')).toBe(true);
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('expands search results arriving after the query while respecting the selected server', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.alternarTodasLasTablas();
      component.servidorSeleccionado.set('56502');
      component.filtroBusqueda.set('HC1LNM');
      fixture.detectChanges();
      expect(component.tablaContraida('56502')).toBe(true);
      component.nodos.set([
        { nodo_local: '56502', nodo: '46818', protocolo: 'iax', callsign: 'HC1LNM' },
        { nodo_local: '59201', nodo: '46818', protocolo: 'iax', callsign: 'HC1LNM' }
      ]);
      fixture.detectChanges();
      expect(component.tablaContraida('56502')).toBe(false);
      expect(component.tablaContraida('59201')).toBe(true);
      expect(element.querySelector('.allstarlink-tabla-scroll')?.textContent).toContain('46818');
      component.servidorSeleccionado.set('todos');
      fixture.detectChanges();
      expect(component.tablaContraida('59201')).toBe(false);
      expect(component.tablaContraida('616262')).toBe(true);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('saves confirmation suppression only when accepted and restores the prompt on reset', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      component.noMostrarConfirmacion.set(true);
      component.cancelarConfirmacion();
      const preferences = TestBed.inject(NoticePreferencesService);
      expect(preferences.isHidden('confirm.asterisk.connect')).toBe(false);
      component.conectarNodo();
      expect(component.noMostrarConfirmacion()).toBe(false);
      component.noMostrarConfirmacion.set(true);
      component.confirmarAccion();
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({ status: 'error', message: 'Rejected' });
      expect(preferences.isHidden('confirm.asterisk.connect')).toBe(true);
      preferences.reset();
      component.conectarNodo();
      expect(component.confirmacionPendiente()).not.toBeNull();
      component.cancelarConfirmacion();
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('warns about an identical existing modality without retrying the command', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      expect(component.confirmacionPendiente()?.mensaje).toContain('se desconectará solo ese enlace');
      expect(component.confirmacionPendiente()?.mensaje).toContain('no se puede verificar la permanencia');
      component.confirmarAccion();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      const message = 'El nodo 46818 ya está conectado con el mismo modo y la misma permanencia solicitados.';
      request.flush({ status: 'error', message }, { status: 409, statusText: 'Conflict' });
      expect(component.resultadoConexion()).toEqual({ texto: message, error: true });
      expect(component.conectando()).toBe(false);
      expect(component.conexionesPendientes()).toEqual([]);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('allows the backend time to disconnect an old permanent link before reconnecting', async () => {
    const { fixture, component, http } = await crearMonitor();
    vi.useFakeTimers();
    try {
      component.nodoRemotoConexion.set('46818');
      component.permanenteConexion.set(true);
      component.modoConexion.set('monitor');
      component.conectarNodo();
      component.confirmarAccion();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      await vi.advanceTimersByTimeAsync(20_000);
      expect(request.cancelled).toBe(false);
      expect(component.conectando()).toBe(true);
      request.flush({ status: 'success', data: { command: 'rpt cmd 616262 ilink 12 46818', lines: ['OK'] } });
      expect(component.resultadoConexion()?.error).toBe(false);
      expect(component.conectando()).toBe(false);
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('displays the actual local target after options arrive asynchronously, in both panels', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      const selector = element.querySelector<HTMLSelectElement>('.allstarlink-conexion select')!;
      expect(component.nodoLocal()).toBe('616262');
      expect(selector.value).toBe('616262');
      expect(selector.selectedOptions[0].textContent?.trim()).toBe('616262');
      component.panelAdminAbierto.set(true);
      fixture.detectChanges();
      await fixture.whenStable();
      const admin = element.querySelector<HTMLSelectElement>('#allstarlink-admin-contenido select[name="local_node"]')!;
      expect(admin.value).toBe('616262');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('confirms mute and unmute only after AMI acceptance and keeps failures unknown', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      const node = {
        nodo_local: '616262', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED',
        audio: { available: true, muted: null, connection_id: 'connection-1' }
      };
      component.nodos.set([node]);
      fixture.detectChanges();
      const button = element.querySelector<HTMLButtonElement>('.allstarlink-audio')!;
      expect(button.disabled).toBe(false);
      expect(button.classList.contains('audio-desconocido')).toBe(true);
      button.click();
      http.expectNone(request => request.method === 'POST');
      fixture.detectChanges();
      expect(element.querySelector('.allstarlink-audio-progreso')).toBeNull();
      component.confirmarAccion();
      const mute = http.expectOne(`${environment.apiUrl}/asterisk/connections/audio`);
      expect(mute.request.body).toEqual({
        local_node: '616262', remote_node: '1964', connection_id: 'connection-1', muted: true
      });
      fixture.detectChanges();
      expect(element.querySelector('.allstarlink-audio-progreso')?.textContent).toBe('Silenciando…');
      expect(button.closest('tr')?.getAttribute('aria-busy')).toBe('true');
      expect(button.classList.contains('muteado')).toBe(false);
      expect(component.nodos()[0].audio?.muted).toBeNull();
      mute.flush({ status: 'success', data: { available: true, muted: true, connection_id: 'connection-1' } });
      fixture.detectChanges();
      expect(button.classList.contains('muteado')).toBe(true);
      expect(button.getAttribute('aria-pressed')).toBe('true');
      expect(element.querySelector('.allstarlink-audio-progreso')).toBeNull();
      expect(button.closest('tr')?.getAttribute('aria-busy')).toBeNull();
      button.click();
      component.confirmarAccion();
      const unmute = http.expectOne(`${environment.apiUrl}/asterisk/connections/audio`);
      expect(unmute.request.body.muted).toBe(false);
      fixture.detectChanges();
      expect(element.querySelector('.allstarlink-audio-progreso')?.textContent).toBe('Habilitando audio…');
      expect(button.classList.contains('muteado')).toBe(true);
      unmute.flush({ status: 'success', data: { available: true, muted: false, connection_id: 'connection-1' } });
      fixture.detectChanges();
      expect(button.classList.contains('muteado')).toBe(false);
      expect(element.querySelector('.allstarlink-audio-progreso')).toBeNull();
      button.click();
      component.confirmarAccion();
      http.expectOne(`${environment.apiUrl}/asterisk/connections/audio`).flush(
        { message: 'MuteAudio rechazado' }, { status: 502, statusText: 'Bad Gateway' }
      );
      expect(component.nodos()[0].audio?.muted).toBeNull();
      expect(component.resultadoPopup()?.error).toBe(true);
      fixture.detectChanges();
      expect(element.querySelector('.allstarlink-audio-progreso')).toBeNull();
      expect(button.closest('tr')?.getAttribute('aria-busy')).toBeNull();
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('allows remote mute only when supported and excludes SIP connections', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.nodos.set([
        { nodo_local: '616262', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED', audio: { available: false, muted: null, reason: 'MuteAudio no disponible' } },
        { nodo_local: '56502', nodo: '1998', protocolo: 'iax', enlace: 'ESTABLISHED', audio: { available: true, muted: false, connection_id: 'remote' } },
        { nodo_local: '56502', nodo: 'SIP-2601', protocolo: 'iax', categoria: 'sip', enlace: 'ESTABLISHED' },
        { nodo_local: '56502', nodo: '1001', protocolo: 'sip', enlace: 'ESTABLISHED' }
      ]);
      fixture.detectChanges();
      const groups = [...element.querySelectorAll<HTMLElement>('.allstarlink-grupo')];
      const remote = groups.find(group => group.textContent?.includes('SIP-2601'))!;
      const primary = groups.find(group => group.textContent?.includes('1964'))!;
      expect(primary.querySelector<HTMLButtonElement>('.allstarlink-audio')?.disabled).toBe(true);
      expect(primary.querySelector<HTMLButtonElement>('.allstarlink-audio')?.title).toBe('MuteAudio no disponible');
      expect(remote.querySelectorAll('.allstarlink-audio')).toHaveLength(1);
      const button = remote.querySelector<HTMLButtonElement>('.allstarlink-audio')!;
      expect(button.disabled).toBe(false);
      button.click();
      expect(component.confirmacionPendiente()?.mensaje).toContain('nodo 1998');
      expect(component.confirmacionPendiente()?.mensaje).toContain('servidor 56502');
      component.confirmarAccion();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/connections/audio`);
      expect(request.request.body).toEqual({ local_node: '56502', remote_node: '1998', connection_id: 'remote', muted: true });
      fixture.detectChanges();
      expect(remote.querySelector('.allstarlink-audio-progreso')?.textContent).toBe('Silenciando…');
      expect(primary.querySelector('.allstarlink-audio-progreso')).toBeNull();
      request.flush({ status: 'success', data: { available: true, muted: true, connection_id: 'remote' } });
      fixture.detectChanges();
      expect(button.classList.contains('muteado')).toBe(true);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('does not highlight confirmed muted links for RX or remote COS and resumes after unmute', async () => {
    const { fixture, component, element } = await crearMonitor();
    try {
      component.intervaloMs.set(-1);
      component.nodos.set([
        { nodo_local: '56502', nodo: '700001', protocolo: 'iax',
          audio: { available: true, muted: true, connection_id: 'muted' } },
        { nodo_local: '59201', nodo: '700001', protocolo: 'iax',
          audio: { available: true, muted: false, connection_id: 'other' } }
      ]);
      component.actividadTiempoReal.set([
        { local_node: '56502', remote_node: '700001', ultima_actividad: new Date().toISOString() }
      ]);
      component.servidoresConCOSTiempoReal.set(['700001']);
      fixture.detectChanges();
      expect(component.estaTransmitiendo(component.nodos()[0])).toBe(false);
      expect(component.estaTransmitiendo(component.nodos()[1])).toBe(true);
      expect(component.grupos().find(group => group.nodoLocal === '56502')?.audioActivo).toBe(false);
      expect(element.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(1);

      component.nodos.update(nodes => nodes.map(node => node.nodo_local === '56502'
        ? { ...node, audio: { available: true, muted: false, connection_id: 'muted' } } : node));
      fixture.detectChanges();
      expect(component.estaTransmitiendo(component.nodos()[0])).toBe(true);
      expect(element.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(2);
    } finally {
      fixture.destroy();
    }
  });

  it('shows server-specific mute guidance even for empty and collapsed tables', async () => {
    const { fixture, component, element } = await crearMonitor();
    try {
      component.nodos.set([]);
      component.tablasLocales.update(tables => tables.map(table => ({
        ...table,
        audio_support: table.nodo_local === '56502' ? 'unavailable'
          : table.nodo_local === '59201' ? 'unknown' : 'available'
      })));
      component.alternarTabla('56502');
      fixture.detectChanges();

      const group = (node: string) => element.querySelector<HTMLElement>(
        `[aria-label="Conexiones del nodo remoto ${node}"]`
      )!;
      expect(group('56502').querySelector('.allstarlink-audio-aviso')?.textContent)
        .toContain('res_mutestream');
      expect(group('56502').querySelector('.allstarlink-tabla-scroll')).toBeNull();
      expect(group('59201').querySelector('.allstarlink-audio-aviso')?.textContent)
        .toContain('No se pudo comprobar');
      expect(element.querySelectorAll('.allstarlink-audio-aviso')).toHaveLength(2);

      component.tablasLocales.update(tables => tables.map(table =>
        table.nodo_local === '56502' ? { ...table, audio_support: 'available' } : table
      ));
      fixture.detectChanges();
      expect(group('56502').querySelector('.allstarlink-audio-aviso')).toBeNull();
    } finally {
      fixture.destroy();
    }
  });

  it('preserves every connection parameter when the view is destroyed and recreated', async () => {
    const primera = await crearMonitor();
    primera.component.nodoLocal.set('56502');
    primera.component.nodoRemotoConexion.set('46818');
    primera.component.modoConexion.set('localmonitor');
    primera.component.permanenteConexion.set(true);
    primera.component.desconectarAntesConexion.set(true);
    primera.component.timeoutConexion.set(42);
    primera.fixture.destroy();

    const { fixture, component, http, element } = await crearMonitor();
    try {
      expect(component.nodoLocal()).toBe('56502');
      expect(component.nodoRemotoConexion()).toBe('46818');
      expect(component.modoConexion()).toBe('localmonitor');
      expect(component.permanenteConexion()).toBe(true);
      expect(component.desconectarAntesConexion()).toBe(true);
      expect(component.timeoutConexion()).toBe(42);
      expect(element.querySelector<HTMLSelectElement>('.allstarlink-conexion select[name="local_node"]')!.value).toBe('56502');
      expect(element.querySelector<HTMLInputElement>('.allstarlink-nodo-fila input')!.value).toBe('46818');
      expect(element.querySelector<HTMLInputElement>('.allstarlink-desconectar-antes input')!.checked).toBe(true);
      expect(component.conectando()).toBe(false);
      expect(component.confirmacionPendiente()).toBeNull();
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('preserves screen preferences when navigating away and returning without restoring dialogs', async () => {
    const primera = await crearMonitor();
    primera.component.filtroBusqueda.set('46818');
    primera.component.servidorSeleccionado.set('56502');
    primera.component.ordenarPor('nodo');
    primera.component.alternarDireccionOrden();
    primera.component.intervaloMs.set(30_000);
    primera.component.panelAdminAbierto.set(true);
    primera.component.alternarTabla('56502');
    primera.component.lsnodesAbierto.set(true);
    primera.component.favoritosAbierto.set(true);
    primera.fixture.destroy();

    const { fixture, component, http, element } = await crearMonitor(null);
    try {
      expect(component.filtroBusqueda()).toBe('46818');
      expect(component.servidorSeleccionado()).toBe('56502');
      expect(component.campoOrden()).toBe('nodo');
      expect(component.direccionOrden()).toBe('desc');
      expect(component.intervaloMs()).toBe(30_000);
      expect(component.panelAdminAbierto()).toBe(true);
      expect(component.tablaContraida('56502')).toBe(true);
      expect(component.tablaContraida('59201')).toBe(false);
      expect(element.querySelector<HTMLInputElement>('input[type="search"]')?.value).toBe('46818');
      expect(element.querySelector<HTMLSelectElement>('.allstarlink-filtro-servidor select')?.value).toBe('56502');
      expect(component.lsnodesAbierto()).toBe(false);
      expect(component.favoritosAbierto()).toBe(false);
      expect(component.confirmacionPendiente()).toBeNull();

      component.filtroBusqueda.set('');
      fixture.detectChanges();
      const grupo = element.querySelector('.allstarlink-grupo')!;
      expect(grupo.querySelector('.allstarlink-servidor-enlace')?.textContent).toBe('56502');
      expect(grupo.querySelector('.allstarlink-tabla-scroll')).toBeNull();
      grupo.querySelector<HTMLButtonElement>('.allstarlink-tabla-toggle')!.click();
      fixture.detectChanges();
      expect(grupo.querySelector('.allstarlink-tabla-scroll')).not.toBeNull();
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('falls back to all servers if the remembered screen filter no longer exists', async () => {
    const primera = await crearMonitor();
    primera.component.servidorSeleccionado.set('999999');
    primera.component.filtroBusqueda.set('46818');
    primera.fixture.destroy();

    const { fixture, component, http } = await crearMonitor();
    try {
      expect(component.servidorSeleccionado()).toBe('todos');
      expect(component.filtroBusqueda()).toBe('46818');
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('falls back to the available primary server if the remembered server no longer exists', async () => {
    const primera = await crearMonitor();
    primera.component.nodoLocal.set('999999');
    primera.component.nodoRemotoConexion.set('46818');
    primera.fixture.destroy();
    const { fixture, component, http } = await crearMonitor();
    try {
      expect(component.nodoLocal()).toBe('616262');
      expect(component.nodoRemotoConexion()).toBe('46818');
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('sends 46818 to the selected 56502 and freezes all confirmed parameters', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      const selector = element.querySelector<HTMLSelectElement>('.allstarlink-conexion select')!;
      selector.value = '56502';
      selector.dispatchEvent(new Event('change'));
      component.nodoRemotoConexion.set('46818');
      component.modoConexion.set('localmonitor');
      fixture.detectChanges();
      element.querySelector<HTMLFormElement>('.allstarlink-conexion form')!.dispatchEvent(
        new Event('submit', { cancelable: true })
      );
      expect(component.confirmacionPendiente()?.mensaje)
        .toBe('Conectar el nodo 46818 a 56502 en modo Local Monitor (temporal). ' + spanish.CONFIRMACION_CAMBIO_MODALIDAD_EXISTENTE);
      http.expectNone(request => request.method === 'POST');
      component.nodoLocal.set('616262');
      component.nodoRemotoConexion.set('99999');
      component.modoConexion.set('connect');
      component.permanenteConexion.set(true);
      component.timeoutConexion.set(60);
      component.confirmarAccion();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(request.request.body).toEqual({
        local_node: '56502', remote_node: '46818', action: 'localmonitor',
        permanent: false, timeout_seconds: 15
      });
      request.flush({ status: 'error', message: 'Respuesta simulada; no se ejecutan conexiones reales.' });
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('immediately shows a pending row and keeps polling a temporary link until established', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    vi.useFakeTimers();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      component.confirmarAccion();
      fixture.detectChanges();
      const pendingRow = () => Array.from(element.querySelectorAll<HTMLTableRowElement>('tbody tr'))
        .find(row => row.querySelector('.allstarlink-columna-nodo')?.textContent?.trim() === '46818');
      expect(pendingRow()?.classList.contains('allstarlink-conexion-pendiente')).toBe(true);
      expect(pendingRow()?.querySelector('.allstarlink-columna-enlace')?.textContent?.trim()).toBe(spanish.ALLSTAR_CONNECTING);

      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({
        status: 'success', data: { command: 'connect', lines: ['OK'] }
      });
      const refresh = (enlace: string) => {
        http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
        http.expectOne(`${nodesUrl}?discovery=true`).flush({
          status: 'success', data: { nodo_principal: '56502', tablas: [
            { nodo_local: '56502', servidor_conectado: true, nodos_disponibles: [] }
          ], resultados: [] }
        });
        http.expectOne(`${nodesUrl}?local_node=56502`).flush({
          status: 'success', data: { resultados: [
            { nodo_local: '56502', nodo: '46818', protocolo: 'iax', enlace }
          ], tablas: [{ nodo_local: '56502', servidor_conectado: true, nodos_disponibles: [] }] }
        });
        fixture.detectChanges();
      };
      await vi.advanceTimersByTimeAsync(1500);
      refresh('CONNECTING');
      expect(pendingRow()?.classList.contains('allstarlink-conexion-pendiente')).toBe(true);
      await vi.advanceTimersByTimeAsync(5000);
      refresh('ESTABLISHED');
      expect(component.conexionesPendientes()).toEqual([]);
      expect(pendingRow()?.classList.contains('allstarlink-conexion-pendiente')).toBe(false);
      expect(pendingRow()?.querySelector('.allstarlink-enlace-establecido')).not.toBeNull();
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('shows server-reported connecting links as pending without a local request', async () => {
    const { fixture, component, element, http } = await crearMonitor();
    try {
      component.nodos.set([{ nodo_local: '56502', nodo: '46818', protocolo: 'iax', enlace: 'CONNECTING' }]);
      fixture.detectChanges();
      const row = element.querySelector('.allstarlink-conexion-pendiente');
      expect(row?.querySelector('.allstarlink-columna-nodo')?.textContent?.trim()).toBe('46818');
      expect(row?.querySelector('.allstarlink-columna-enlace')?.textContent?.trim()).toBe(spanish.ALLSTAR_CONNECTING);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it.each([
    { status: 409, statusText: 'Conflict', message: 'Conexión rechazada para evitar un bucle: ya existe una ruta visible (56502 -> 59201 -> 46818)' },
    { status: 503, statusText: 'Service Unavailable', message: 'No se pudo validar la topología: no se pudieron consultar los enlaces del nodo 59201' },
  ])('shows a topology validation failure ($status) and removes the pending connection', async failure => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(false);
      component.conectarNodo();
      component.confirmarAccion();
      component.nodos.update(nodos => [...nodos,
        { nodo_local: '56502', nodo: '46818', protocolo: 'iax', enlace: 'CONNECTING' }
      ]);
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush(
        { status: 'error', message: failure.message },
        { status: failure.status, statusText: failure.statusText }
      );
      fixture.detectChanges();
      expect(component.resultadoConexion()).toEqual({ texto: failure.message, error: true });
      expect(component.resultadoPopup()?.error).toBe(true);
      expect(component.conexionesPendientes()).toEqual([]);
      expect(component.grupos().flatMap(grupo => grupo.nodos).some(nodo => nodo.nodo === '46818')).toBe(false);
      expect(component.conectando()).toBe(false);
      expect(element.textContent).toContain(failure.message);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('does not execute a cancelled connection', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      component.cancelarConfirmacion();
      component.confirmarAccion();
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('binds the disconnect checkbox and freezes it with the selected server at confirmation', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      const checkbox = element.querySelector<HTMLInputElement>('.allstarlink-desconectar-antes input')!;
      expect(checkbox.checked).toBe(false);
      checkbox.checked = true;
      checkbox.dispatchEvent(new Event('change'));
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.modoConexion.set('localmonitor');
      component.timeoutConexion.set(42);
      component.conectarNodo();
      expect(component.confirmacionPendiente()?.mensaje).toContain('Se desconectarán todos los nodos del servidor 56502.');
      http.expectNone(request => request.method === 'POST');
      component.desconectarAntesConexion.set(false);
      component.nodoLocal.set('616262');
      component.nodoRemotoConexion.set('99999');
      component.modoConexion.set('connect');
      component.permanenteConexion.set(true);
      component.timeoutConexion.set(5);
      component.confirmarAccion();
      await fixture.whenStable();
      const pendingRow = element.querySelector('.allstarlink-conexion-pendiente');
      expect(pendingRow?.querySelector('.allstarlink-columna-nodo')?.textContent?.trim()).toBe('46818');
      expect(pendingRow?.querySelector('.allstarlink-columna-enlace')?.textContent?.trim()).toBe(spanish.ALLSTAR_CONNECTING);
      const lista = respuestaServidor('56502');
      lista.data.resultados = [
        { nodo_local: '56502', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED' },
        { nodo_local: '56502', nodo: '1998', protocolo: 'iax', enlace: 'ESTABLISHED' },
        { nodo_local: '616262', nodo: '8888', protocolo: 'iax', enlace: 'ESTABLISHED' }
      ];
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(lista);
      for (const remoto of ['1964', '1998']) {
        const desconexion = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
        expect(desconexion.request.body).toEqual({
          local_node: '56502', remote_node: remoto, action: 'disconnect', permanent: false
        });
        desconexion.flush({ status: 'success', data: { command: 'disconnect', lines: [] } });
      }
      http.expectNone(request => request.method === 'POST');
      lista.data.resultados = [];
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(lista);
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(request.request.body).toEqual({
        local_node: '56502', remote_node: '46818', action: 'localmonitor',
        permanent: false, timeout_seconds: 42
      });
      request.flush({ status: 'error', message: 'No se confirmó la desconexión previa.' });
      expect(component.resultadoConexion()?.error).toBe(true);
      expect(component.conexionesPendientes()).toEqual([]);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('stops before connecting when an individual disconnection fails', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.confirmarAccion();
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502'));
      const desconexion = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(desconexion.request.body.action).toBe('disconnect');
      desconexion.flush({ status: 'error', message: 'Desconexión rechazada.' });
      http.expectNone(request => request.method === 'POST');
      expect(component.resultadoConexion()).toEqual({ texto: 'Desconexión rechazada.', error: true });
      expect(component.conectando()).toBe(false);
      expect(component.conexionesPendientes()).toEqual([]);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('waits for an empty list before connecting with permanent mode preserved', async () => {
    const { fixture, component, http } = await crearMonitor();
    vi.useFakeTimers();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.modoConexion.set('monitor');
      component.permanenteConexion.set(true);
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.confirmarAccion();
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502'));
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({ status: 'success' });
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502'));
      http.expectNone(request => request.method === 'POST');
      expect(component.desconectandoAntesConexion()).toBe(true);
      await vi.advanceTimersByTimeAsync(500);
      const vacia = respuestaServidor('56502');
      vacia.data.resultados = [];
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(vacia);
      const conexion = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(conexion.request.body).toEqual({
        local_node: '56502', remote_node: '46818', action: 'monitor',
        permanent: true, timeout_seconds: 15
      });
      conexion.flush({ status: 'success', data: { command: 'connect', lines: [] } });
      expect(component.desconectandoAntesConexion()).toBe(false);
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('does not treat an unreachable server as an empty list', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.confirmarAccion();
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502', false));
      http.expectNone(request => request.method === 'POST');
      expect(component.resultadoConexion()?.error).toBe(true);
      expect(component.conectando()).toBe(false);
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('connects without sending disconnect commands when the selected server is already empty', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.confirmarAccion();
      const vacia = respuestaServidor('56502');
      vacia.data.resultados = [];
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(vacia);
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(vacia);
      const conexion = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(conexion.request.body.action).toBe('connect');
      conexion.flush({ status: 'success', data: { command: 'connect', lines: [] } });
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('never connects if disconnection cannot be confirmed within the deadline', async () => {
    const { fixture, component, http } = await crearMonitor();
    vi.useFakeTimers();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.confirmarAccion();
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502'));
      http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({ status: 'success' });
      http.expectOne(`${nodesUrl}?local_node=56502`).flush(respuestaServidor('56502'));
      await vi.advanceTimersByTimeAsync(500);
      const pendiente = http.expectOne(`${nodesUrl}?local_node=56502`);
      await vi.advanceTimersByTimeAsync(14_500);
      expect(pendiente.cancelled).toBe(true);
      expect(component.conectando()).toBe(false);
      expect(component.resultadoConexion()?.error).toBe(true);
      expect(component.conexionesPendientes()).toEqual([]);
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('does not disconnect anything when the replacement connection is cancelled', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoRemotoConexion.set('46818');
      component.desconectarAntesConexion.set(true);
      component.conectarNodo();
      component.cancelarConfirmacion();
      component.confirmarAccion();
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('keeps both selectors synchronized when options are replaced without changing the chosen node', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.panelAdminAbierto.set(true);
      fixture.detectChanges();
      await fixture.whenStable();
      const selector = element.querySelector<HTMLSelectElement>('.allstarlink-conexion select')!;
      const admin = element.querySelector<HTMLSelectElement>('#allstarlink-admin-contenido select[name="local_node"]')!;
      selector.value = '56502';
      selector.dispatchEvent(new Event('change'));
      await fixture.whenStable();
      expect(admin.value).toBe('56502');
      component.tablasLocales.update(tablas => [
        { nodo_local: '10000', servidor_conectado: true, nodos_disponibles: [] },
        ...tablas.slice().reverse()
      ]);
      fixture.detectChanges();
      await fixture.whenStable();
      expect(selector.value).toBe('56502');
      expect(admin.value).toBe('56502');
      expect(component.nodoLocal()).toBe('56502');
      admin.value = '59201';
      admin.dispatchEvent(new Event('change'));
      await fixture.whenStable();
      expect(component.nodoLocal()).toBe('59201');
      expect(selector.value).toBe('59201');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('executes the administrative operation on the node shown in its confirmation', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.ejecutarComando();
      expect(component.confirmacionPendiente()?.mensaje).toContain('56502');
      component.nodoLocal.set('616262');
      component.accionSeleccionada.set('other_command');
      component.confirmarAccion();
      const request = http.expectOne(`${environment.apiUrl}/asterisk/commands`);
      expect(request.request.body).toEqual({
        local_node: '56502', action: 'restart', permanent: false
      });
      TestBed.inject(NoticePreferencesService).hide('notice.asterisk.command.other_command');
      request.flush({ status: 'success', data: { command: 'simulated', lines: [] } });
      fixture.detectChanges();
      expect(component.resultadoPopup()).not.toBeNull();
      expect(fixture.nativeElement.querySelector('.allstarlink-resultado input[type="checkbox"]')).toBeNull();
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('rejects a local node not present in the server list without offering confirmation', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('999999');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      expect(component.confirmacionPendiente()).toBeNull();
      expect(component.resultadoPopup()?.error).toBe(true);
      expect(component.resultadoPopup()?.lineas.join(' ')).toContain('999999');
      http.expectNone(request => request.method === 'POST');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('blocks a confirmed connection if its local server is no longer available', async () => {
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodoLocal.set('56502');
      component.nodoRemotoConexion.set('46818');
      component.conectarNodo();
      component.tablasLocales.update(tablas => tablas.filter(tabla => tabla.nodo_local !== '56502'));
      component.nodos.update(nodos => nodos.filter(nodo => nodo.nodo_local !== '56502'));
      component.confirmarAccion();
      http.expectNone(request => request.method === 'POST');
      expect(component.resultadoPopup()?.error).toBe(true);
      expect(component.resultadoPopup()?.lineas.join(' ')).toContain('56502');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('clears every node table when server discovery returns an error response', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.cargar();
      http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
      http.expectOne(`${nodesUrl}?discovery=true`).flush({
        status: 'error',
        message: 'No se pudo cargar el listado de nodos.'
      });
      fixture.detectChanges();

      expect(component.tablasLocales()).toEqual([]);
      expect(component.nodos()).toEqual([]);
      expect(component.grupos()).toEqual([]);
      expect(element.querySelectorAll('.allstarlink-tabla')).toHaveLength(0);
      expect(element.querySelector('.allstarlink-error')?.textContent).toContain('No se pudo cargar');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('clears every node table when server discovery fails at the network level', async () => {
    const { fixture, component, http, element } = await crearMonitor();
    try {
      component.cargar();
      http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
      http.expectOne(`${nodesUrl}?discovery=true`).flush(
        { message: 'Servicio no disponible' },
        { status: 503, statusText: 'Unavailable' }
      );
      fixture.detectChanges();

      expect(component.tablasLocales()).toEqual([]);
      expect(component.nodos()).toEqual([]);
      expect(component.grupos()).toEqual([]);
      expect(element.querySelectorAll('.allstarlink-tabla')).toHaveLength(0);
      expect(element.querySelector('.allstarlink-error')?.textContent).toContain('Servicio no disponible');
      http.verify();
    } finally {
      fixture.destroy();
    }
  });

  it('connects to live activity only when selected, highlights and prioritizes active links, then closes the stream', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http } = await crearMonitor();
    try {
      component.nodos.set([
        { nodo_local: '616262', nodo: '700001', protocolo: 'iax' },
        { nodo_local: '56502', nodo: '700001', protocolo: 'iax' },
        { nodo_local: '56502', nodo: '10001', protocolo: 'iax' }
      ]);
      component.ordenarPor('nodo');
      component.cambiarIntervalo('-1');
      fixture.detectChanges();
      expect(fixture.nativeElement.querySelector('.allstarlink-controles .allstarlink-actualizar')).toBeNull();
      expect(fixture.nativeElement.querySelector('.allstarlink-tiempo-real-fila')).toBeNull();
      expect(fixture.nativeElement.querySelector('.allstarlink-controles .allstarlink-tiempo-real-indicador')?.getAttribute('aria-label')).toBeTruthy();

      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success',
        data: [{ local_node: '56502', remote_node: '10001', ultima_actividad: new Date().toISOString() }]
      });
      fixture.detectChanges();
      expect(component.estaTransmitiendo(component.nodos()[2])).toBe(true);

      const socket = FakeActivityWebSocket.instance;
      expect(socket?.url).toBe(`${environment.wsUrl}/allstarlink/activity/live`);
      socket?.open();
      socket?.sendMessage(JSON.stringify({
        status: 'success',
        data: [
          { local_node: '616262', remote_node: '700001', ultima_actividad: new Date().toISOString() },
          { local_node: '56502', remote_node: '10001', ultima_actividad: new Date().toISOString() }
        ]
      }));
      fixture.detectChanges();

      expect(component.estaTransmitiendo(component.nodos()[0])).toBe(true);
      expect(component.estaTransmitiendo(component.nodos()[1])).toBe(false);
      expect(component.estaTransmitiendo(component.nodos()[2])).toBe(true);
      expect(component.gruposFiltrados().find(grupo => grupo.nodoLocal === '56502')?.nodos[0].nodo).toBe('10001');
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(2);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(2);
      expect(component.estadoActividadTiempoReal()).toBe('connected');

      socket?.sendMessage(JSON.stringify({ status: 'success', data: [] }));
      fixture.detectChanges();
      expect(component.gruposFiltrados().find(grupo => grupo.nodoLocal === '56502')?.nodos[0].nodo).toBe('10001');
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(0);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(0);

      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], server_nodes: ['56502'] }));
      fixture.detectChanges();
      expect(component.grupos().find(grupo => grupo.nodoLocal === '56502')?.audioActivo).toBe(true);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(1);

      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], server_nodes: ['700001'] }));
      fixture.detectChanges();
      expect(component.estaTransmitiendo(component.nodos()[0])).toBe(true);
      expect(component.estaTransmitiendo(component.nodos()[1])).toBe(true);
      expect(component.estaTransmitiendo(component.nodos()[2])).toBe(false);

      socket?.sendMessage(JSON.stringify({ status: 'success', data: [] }));
      fixture.detectChanges();
      expect(component.estaTransmitiendo(component.nodos()[0])).toBe(false);
      expect(component.estaTransmitiendo(component.nodos()[2])).toBe(false);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(0);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(0);
      expect(component.gruposFiltrados().find(grupo => grupo.nodoLocal === '56502')?.nodos[0].nodo).toBe('700001');

      component.cambiarIntervalo('0');
      fixture.detectChanges();
      expect(fixture.nativeElement.querySelector('.allstarlink-controles .allstarlink-actualizar')).not.toBeNull();
      expect(fixture.nativeElement.querySelector('.allstarlink-controles .allstarlink-tiempo-real-indicador')).toBeNull();
      expect(component.actividadTiempoReal()).toHaveLength(0);
      expect(component.estadoActividadTiempoReal()).toBe('');
      expect(socket?.readyState).toBe(3);
      http.verify();
    } finally {
      fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('synchronizes another browser’s mute changes through fallback and live revisions', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http } = await crearMonitor();
    try {
      component.cambiarIntervalo('-1');
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success', data: [], connection_revisions: { '616262': 1 }
      });
      const state = (muted: boolean) => ({
        status: 'success',
        data: {
          tablas: [{ nodo_local: '616262', servidor_conectado: true, nodos_disponibles: [] }],
          resultados: [{
            nodo_local: '616262', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED',
            audio: { available: true, muted, connection_id: 'connection-1' }
          }]
        }
      });
      http.expectOne(`${nodesUrl}?local_node=616262`).flush(state(true));
      expect(component.nodos().find(node => node.nodo_local === '616262')?.audio?.muted).toBe(true);

      const socket = FakeActivityWebSocket.instance;
      socket?.open();
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connection_revisions: { '616262': 1 } }));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connection_revisions: { '616262': 2 } }));
      const olderRefresh = http.expectOne(`${nodesUrl}?local_node=616262`);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connection_revisions: { '616262': 3 } }));
      olderRefresh.flush(state(true));
      http.expectOne(`${nodesUrl}?local_node=616262`).flush(state(false));
      expect(component.nodos().find(node => node.nodo_local === '616262')?.audio?.muted).toBe(false);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connection_revisions: { '616262': 3 } }));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      http.expectNone(`${nodesUrl}?local_node=56502`);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connection_revisions: {} }));
      http.expectOne(`${nodesUrl}?local_node=616262`).flush(state(false));
      http.verify();
    } finally {
      fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('refreshes only the server whose live connection snapshot adds a new IAXRpt row', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http } = await crearMonitor();
    try {
      component.cambiarIntervalo('-1');
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success',
        data: [],
        server_nodes: [],
        connections: { '56502': ['1964'], '59201': ['1964'], '616262': ['1964'] }
      });

      const socket = FakeActivityWebSocket.instance;
      socket?.open();
      socket?.sendMessage(JSON.stringify({
        status: 'success',
        data: [],
        connections: { '56502': ['1964'], '59201': ['1964'], '616262': ['1964', 'IAXRPT'] }
      }));

      const refresh = http.expectOne(`${nodesUrl}?local_node=616262`);
      refresh.flush({
        status: 'success',
        data: {
          count: 2,
          tablas: [{ nodo_local: '616262', servidor_conectado: true, nodos_disponibles: [] }],
          resultados: [
            { nodo_local: '616262', nodo: '1964', protocolo: 'iax' },
            { nodo_local: '616262', nodo: 'IAXRPT', protocolo: 'iax', categoria: 'iaxrpt' }
          ]
        }
      });
      expect(component.nodos()).toContainEqual(
        expect.objectContaining({ nodo_local: '616262', nodo: 'IAXRPT', categoria: 'iaxrpt' })
      );

      socket?.sendMessage(JSON.stringify({
        status: 'success',
        data: [],
        connections: { '56502': ['1964'], '59201': ['1964'], '616262': ['1964', 'IAXRPT'] }
      }));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      http.verify();
    } finally {
      fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('refreshes SIP calls through HTTP fallback and WebSocket without changing other servers or RPT rows', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http } = await crearMonitor();
    try {
      const sip = { nodo_local: '616262', nodo: 'phone-portal', protocolo: 'sip', contacto: 'sip:phone@example.invalid' };
      const refreshServer = (connected: boolean) => {
        http.expectOne(`${nodesUrl}?local_node=616262`).flush({
          status: 'success',
          data: {
            count: connected ? 2 : 1,
            tablas: [{ nodo_local: '616262', servidor_conectado: true, nodos_disponibles: [] }],
            resultados: [
              { nodo_local: '616262', nodo: '1964', protocolo: 'iax' },
              ...(connected ? [sip] : [])
            ]
          }
        });
      };
      component.cambiarIntervalo('-1');
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success', data: [],
        connections: { '616262': ['1964'] },
        sip_connections: { '616262': ['phone-portal'], '56502': [], '59201': [] }
      });
      refreshServer(true);
      expect(component.nodos()).toContainEqual(sip);
      const socket = FakeActivityWebSocket.instance;
      socket?.open();
      const snapshot = {
        status: 'success', data: [], connections: { '616262': ['1964'] },
        sip_connections: { '616262': ['phone-portal'] }
      };
      socket?.sendMessage(JSON.stringify(snapshot));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], connections: { '616262': ['1964'] } }));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      socket?.sendMessage(JSON.stringify({ ...snapshot, sip_connections: { '616262': [] } }));
      refreshServer(false);
      expect(component.nodos().some(node => node.protocolo === 'sip')).toBe(false);
      socket?.sendMessage(JSON.stringify(snapshot));
      refreshServer(true);
      socket?.sendMessage(JSON.stringify(snapshot));
      http.expectNone(`${nodesUrl}?local_node=616262`);
      expect(component.nodos().filter(node => node.nodo_local === '616262')).toHaveLength(2);
      http.verify();
    } finally {
      fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('highlights only receiving SIP audio and its server, clearing both on silence while the call remains connected', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http } = await crearMonitor();
    try {
      const sip = { nodo_local: '616262', nodo: 'phone-portal', protocolo: 'sip' };
      const otherSIP = { ...sip, nodo_local: '56502' };
      const iax = { ...sip, protocolo: 'iax' };
      const numericSIP = { nodo_local: '616262', nodo: '700001', protocolo: 'sip' };
      component.nodos.set([sip, otherSIP, iax, numericSIP]);
      component.cambiarIntervalo('-1');
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success',
        data: [{ local_node: '616262', remote_node: 'SIP/phone-portal', ultima_actividad: new Date().toISOString() }],
        sip_connections: {
          '616262': ['phone-portal', '700001'], '56502': ['phone-portal']
        }
      });
      fixture.detectChanges();
      expect(component.estaTransmitiendo(sip)).toBe(true);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(1);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(1);

      const socket = FakeActivityWebSocket.instance;
      socket?.open();
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [] }));
      fixture.detectChanges();
      expect(component.estaTransmitiendo(sip)).toBe(false);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(0);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(0);

      const receive = (local: string, remote: string) => {
        socket?.sendMessage(JSON.stringify({
          status: 'success',
          data: [{ local_node: local, remote_node: remote, ultima_actividad: new Date().toISOString() }]
        }));
        fixture.detectChanges();
      };
      receive('616262', 'SIP/phone-portal');
      expect(component.estaTransmitiendo(sip)).toBe(true);
      expect(component.estaTransmitiendo(otherSIP)).toBe(false);
      expect(component.estaTransmitiendo(iax)).toBe(false);
      expect(component.grupos().find(grupo => grupo.nodoLocal === '616262')?.audioActivo).toBe(true);
      expect(component.grupos().find(grupo => grupo.nodoLocal === '56502')?.audioActivo).toBe(false);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(1);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(1);
      receive('56502', 'SIP/phone-portal');
      expect(component.estaTransmitiendo(sip)).toBe(false);
      expect(component.estaTransmitiendo(otherSIP)).toBe(true);
      receive('616262', 'phone-portal');
      expect(component.estaTransmitiendo(sip)).toBe(false);
      expect(component.estaTransmitiendo(iax)).toBe(true);

      socket?.sendMessage(JSON.stringify({ status: 'success', data: [], server_nodes: ['700001'] }));
      expect(component.estaTransmitiendo(numericSIP)).toBe(false);
      socket?.sendMessage(JSON.stringify({ status: 'success', data: [] }));
      fixture.detectChanges();
      expect(component.nodos()).toContainEqual(sip);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(0);
      expect(fixture.nativeElement.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(0);
      http.verify();
    } finally {
      fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('remembers real-time mode and reopens its socket when returning to the screen', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const primera = await crearMonitor();
    try {
      primera.component.cambiarIntervalo('-1');
      primera.http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success', data: [], server_nodes: []
      });
      const primerSocket = FakeActivityWebSocket.instance;
      primerSocket?.open();
      primera.fixture.destroy();
      expect(primerSocket?.readyState).toBe(3);
      expect(primera.component.intervaloMs()).toBe(-1);

      const vuelta = TestBed.createComponent(AllstarlinkComponent);
      try {
        vuelta.detectChanges();
        const http = TestBed.inject(HttpTestingController);
        http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({
          status: 'success', data: []
        });
        http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({
          status: 'success', data: []
        });
        http.expectOne(`${nodesUrl}?discovery=true`).flush({
          status: 'success', data: { nodo_principal: '', tablas: [], resultados: [] }
        });
        http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
          status: 'success', data: [], server_nodes: []
        });
        const nuevoSocket = FakeActivityWebSocket.instance;
        expect(nuevoSocket).not.toBe(primerSocket);
        expect(nuevoSocket?.url).toBe(`${environment.wsUrl}/allstarlink/activity/live`);
        expect(vuelta.componentInstance.intervaloMs()).toBe(-1);
        nuevoSocket?.open();
        expect(vuelta.componentInstance.estadoActividadTiempoReal()).toBe('connected');
        http.verify();
      } finally {
        vuelta.destroy();
      }
    } finally {
      primera.fixture.destroy();
      vi.unstubAllGlobals();
    }
  });

  it('clears COS rows and header indicators within 500ms of an HTTP fallback update', async () => {
    vi.stubGlobal('WebSocket', FakeActivityWebSocket);
    const { fixture, component, http, element } = await crearMonitor();
    vi.useFakeTimers();
    try {
      component.nodos.set([
        { nodo_local: '616262', nodo: '10001', protocolo: 'iax' },
        { nodo_local: '616262', nodo: '56502', protocolo: 'iax' }
      ]);
      component.ordenarPor('nodo');
      component.cambiarIntervalo('-1');
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success', data: [], server_nodes: ['56502']
      });
      fixture.detectChanges();
      expect(element.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(1);
      expect(element.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(2);
      vi.advanceTimersByTime(499);
      http.expectNone(`${environment.apiUrl}/allstarlink/activity?recent=true`);
      vi.advanceTimersByTime(1);
      http.expectOne(`${environment.apiUrl}/allstarlink/activity?recent=true`).flush({
        status: 'success', data: [], server_nodes: []
      });
      fixture.detectChanges();
      expect(element.querySelectorAll('.allstarlink-nodo-audio-activo')).toHaveLength(0);
      expect(element.querySelectorAll('.allstarlink-grupo-audio-indicador')).toHaveLength(0);
      expect(component.gruposFiltrados().find(grupo => grupo.nodoLocal === '616262')?.nodos[0].nodo).toBe('56502');
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });
});

function descubrirServidores(http: HttpTestingController): void {
  http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
  http.expectOne(`${nodesUrl}?discovery=true`).flush({
    status: 'success',
    data: { count: 0, nodo_principal: '616265', tablas, resultados: [] }
  });
}

function respuestaServidor(local: string, conectado = true) {
  return {
    status: 'success',
    data: {
      count: conectado ? 1 : 0,
      tablas: [{ nodo_local: local, servidor_conectado: conectado, nodos_disponibles: [] }],
      resultados: conectado ? [{ nodo_local: local, nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED' }] : []
    }
  };
}

describe('Allstarlink server selection', () => {
  beforeEach(async () => {
    localStorage.clear();
    TestBed.configureTestingModule({
      imports: [AllstarlinkComponent],
      providers: [provideHttpClient(), provideHttpClientTesting()]
    });
    const translation = TestBed.inject(TranslationService);
    TestBed.inject(HttpTestingController).expectOne('./assets/i18n/es.json').flush(spanish);
    await translation.loadLanguage('es');
  });

  it('puts the primary table first and shows remote metadata even before AMI responds', async () => {
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    const component = fixture.componentInstance;
    component.intervaloMs.set(0);
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    http.expectOne(`${environment.apiUrl}/allstarlink/activity`).flush({ status: 'success', data: [] });
    http.expectOne(`${nodesUrl}?discovery=true`).flush({
      status: 'success',
      data: {
        nodo_principal: '700003',
        tablas: [
          { nodo_local: '700002', descripcion: 'Radio Madrid', hostname: 'radio.example.org', servidor_conectado: false, nodos_disponibles: [] },
          { nodo_local: '700001', descripcion: 'Radio local', ip: '192.0.2.10', servidor_conectado: false, nodos_disponibles: [] },
          { nodo_local: '700003', descripcion: 'Radio principal', ip: '192.0.2.20', servidor_conectado: false, nodos_disponibles: [] },
          { nodo_local: '700004', servidor_conectado: false, nodos_disponibles: [] }
        ],
        resultados: []
      }
    });
    await fixture.whenStable();
    fixture.detectChanges();
    const element = fixture.nativeElement as HTMLElement;
    const titulos = Array.from(element.querySelectorAll('.allstarlink-grupo-titulo'), titulo => titulo.textContent?.trim());
    expect(titulos).toEqual(['700003 - Radio principal - 192.0.2.20', '700001 - Radio local - 192.0.2.10', '700002 - Radio Madrid - radio.example.org', '700004']);
    expect(Array.from(element.querySelectorAll('.allstarlink-grupo-titulo strong'), nodo => nodo.textContent))
      .toEqual(['700003', '700001', '700002', '700004']);
    const detalles = Array.from(element.querySelectorAll('.allstarlink-grupo-detalle'));
    expect(detalles).toHaveLength(3);
    for (const detalle of detalles) {
      expect(getComputedStyle(detalle).fontWeight).toBe('400');
      expect(detalle.querySelector('strong, b')).toBeNull();
    }
    expect(element.querySelectorAll('h4')[0].textContent).toContain('Nodo principal');
    expect(Array.from(element.querySelectorAll('h4')).some(titulo => titulo.textContent?.includes('Nodo remoto'))).toBe(false);
    component.nodoPrincipal.set('700004');
    expect(component.grupos().map(grupo => grupo.nodoLocal)).toEqual(['700004', '700001', '700002', '700003']);
    for (const local of ['700001', '700002', '700003', '700004']) {
      http.expectOne(`${nodesUrl}?local_node=${local}`).flush(respuestaServidor(local));
    }
    http.verify();
    fixture.destroy();
  });

  it('keeps private connections under their own servers without adding server options', async () => {
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    fixture.componentInstance.intervaloMs.set(0);
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    descubrirServidores(http);
    http.expectOne(`${nodesUrl}?local_node=616265`).flush({
      status: 'success',
      data: {
        count: 3,
        nodo_principal: '616265',
        tablas: ['616265', '700001'].map(nodo_local => ({
          nodo_local, servidor_conectado: true, nodos_disponibles: []
        })),
        resultados: [
          { nodo_local: '616265', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED' },
          { nodo_local: '616265', nodo: '1998', protocolo: 'iax', enlace: 'ESTABLISHED' },
          { nodo_local: '700001', nodo: '1964', protocolo: 'iax', enlace: 'ESTABLISHED' }
        ]
      }
    });
    http.expectOne(`${nodesUrl}?local_node=700001`).flush(respuestaServidor('700001'));
    await fixture.whenStable();
    fixture.detectChanges();
    const element = fixture.nativeElement as HTMLElement;
    const selector = element.querySelector<HTMLSelectElement>('select[aria-label="Mostrar servidor"]')!;
    expect(Array.from(selector.options, option => option.value)).toEqual(['todos', '616265', '700001']);
    const main = element.querySelector('[aria-label="Conexiones del nodo principal 616265"]')!;
    const remote = element.querySelector('[aria-label="Conexiones del nodo remoto 700001"]')!;
    expect(element.querySelectorAll('.allstarlink-grupo')).toHaveLength(2);
    expect(main.textContent).toContain('1964');
    expect(main.textContent).toContain('1998');
    expect(remote.textContent).toContain('1964');
    selector.value = '700001';
    selector.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-grupo')).toHaveLength(1);
    expect(element.querySelector('.allstarlink-grupo')?.getAttribute('aria-label'))
      .toBe('Conexiones del nodo remoto 700001');
    http.verify();
    fixture.destroy();
  });

  it('selects a connection server from its header and toggles individual and all tables', async () => {
    localStorage.setItem('amerimon.admin.token', 'e30.eyJyb2xlIjoiQSJ9.signature');
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    fixture.componentInstance.intervaloMs.set(0);
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    http.expectOne(`${environment.apiUrl}/asterisk/commands`).flush({ status: 'success', data: [] });
    descubrirServidores(http);
    http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
    http.expectOne(`${nodesUrl}?local_node=700001`).flush(respuestaServidor('700001'));
    await fixture.whenStable();
    fixture.detectChanges();

    const element = fixture.nativeElement as HTMLElement;
    const grupoRemoto = element.querySelector<HTMLElement>(
      '[aria-label="Conexiones del nodo remoto 700001"]'
    )!;
    const servidor = grupoRemoto.querySelector<HTMLButtonElement>('.allstarlink-servidor-enlace')!;
    servidor.click();
    fixture.detectChanges();
    await fixture.whenStable();
    expect(fixture.componentInstance.nodoLocal()).toBe('700001');
    expect(element.querySelector<HTMLSelectElement>('.allstarlink-conexion select')?.value).toBe('700001');
    expect(servidor.getAttribute('aria-label')).toBe('Seleccionar servidor 700001 para la conexión');

    const toggleTable = grupoRemoto.querySelector<HTMLButtonElement>('.allstarlink-tabla-toggle')!;
    expect(grupoRemoto.querySelector('h4')?.firstElementChild).toBe(toggleTable);
    expect(toggleTable.getAttribute('aria-label')).toBe('Contraer tabla');
    expect(toggleTable.querySelector('.fa-chevron-down')).not.toBeNull();
    toggleTable.click();
    fixture.detectChanges();
    expect(grupoRemoto.querySelector('h4')).not.toBeNull();
    expect(grupoRemoto.querySelector('.allstarlink-tabla-scroll')).toBeNull();
    expect(toggleTable.getAttribute('aria-label')).toBe('Desplegar tabla');
    expect(toggleTable.querySelector('.fa-chevron-right')).not.toBeNull();

    const toggleAll = element.querySelector<HTMLButtonElement>('.allstarlink-tablas-global')!;
    expect(element.querySelector('.allstarlink-filtros')?.firstElementChild).toBe(toggleAll);
    expect(toggleAll.nextElementSibling?.classList.contains('allstarlink-filtro-servidor')).toBe(true);
    expect(toggleAll.getAttribute('aria-label')).toBe('Contraer todas las tablas');
    expect(toggleAll.title).toBe('Contraer todas las tablas');
    expect(toggleAll.querySelector('.fa-chevron-down')).not.toBeNull();
    toggleAll.click();
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(0);
    expect(element.querySelectorAll('.allstarlink-grupo h4')).toHaveLength(2);
    expect(toggleAll.getAttribute('aria-label')).toBe('Desplegar todas las tablas');
    expect(toggleAll.title).toBe('Desplegar todas las tablas');
    expect(toggleAll.querySelector('.fa-chevron-right')).not.toBeNull();
    for (const toggle of element.querySelectorAll('.allstarlink-grupo .allstarlink-tabla-toggle')) {
      expect(toggle.getAttribute('aria-expanded')).toBe('false');
    }

    toggleAll.click();
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(2);
    expect(toggleAll.getAttribute('aria-label')).toBe('Contraer todas las tablas');
    expect(toggleAll.querySelector('.fa-chevron-down')).not.toBeNull();
    for (const toggle of element.querySelectorAll('.allstarlink-grupo .allstarlink-tabla-toggle')) {
      expect(toggle.getAttribute('aria-expanded')).toBe('true');
    }

    const filtro = element.querySelector<HTMLSelectElement>('select[aria-label="Mostrar servidor"]')!;
    filtro.value = '700001';
    filtro.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    toggleAll.click();
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-grupo h4')).toHaveLength(1);
    expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(0);

    filtro.value = 'todos';
    filtro.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-grupo h4')).toHaveLength(2);
    expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(0);
    toggleAll.click();
    fixture.detectChanges();
    expect(element.querySelectorAll('.allstarlink-tabla-scroll')).toHaveLength(2);
    http.verify();
    fixture.destroy();
  });

  it('renders the primary node while another server is still waiting and allows refreshing', () => {
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    const component = fixture.componentInstance;
    component.intervaloMs.set(0);
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    descubrirServidores(http);
    const remote = http.expectOne(`${nodesUrl}?local_node=700001`);
    http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
    fixture.detectChanges();

    const element = fixture.nativeElement as HTMLElement;
    expect(component.cargando()).toBe(false);
    expect(component.error()).toBe('');
    expect(element.querySelector('[aria-label="Conexiones del nodo principal 616265"]')?.textContent).toContain('1964');
    expect(element.querySelector('[aria-label="Conexiones del nodo remoto 700001"]')?.textContent)
      .toContain('Conectando en segundo plano');
    expect(element.querySelector<HTMLButtonElement>('.allstarlink-actualizar')?.disabled).toBe(false);

    component.cargar();
    descubrirServidores(http);
    http.expectNone(`${nodesUrl}?local_node=700001`);
    http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
    remote.flush(respuestaServidor('700001'));
    http.verify();
    fixture.destroy();
  });

  it('retries a failing secondary independently until it connects, even with polling disabled', () => {
    vi.useFakeTimers();
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    try {
      const component = fixture.componentInstance;
      component.intervaloMs.set(0);
      fixture.detectChanges();
      const http = TestBed.inject(HttpTestingController);
      descubrirServidores(http);
      http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
      http.expectOne(`${nodesUrl}?local_node=700001`).flush(respuestaServidor('700001', false));
      fixture.detectChanges();
      expect(component.error()).toBe('');
      expect(component.erroresServidor()['700001']).toContain('700001');
      expect((fixture.nativeElement as HTMLElement).querySelector('.allstarlink > .allstarlink-error')).toBeNull();
      expect((fixture.nativeElement as HTMLElement).textContent).not.toContain(component.erroresServidor()['700001']);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain('Reintentando en segundo plano');

      vi.advanceTimersByTime(5000);
      http.expectNone(`${nodesUrl}?local_node=616265`);
      http.expectOne(`${nodesUrl}?local_node=700001`).flush(
        { message: 'Servidor remoto no disponible' }, { status: 503, statusText: 'Unavailable' }
      );
      expect(component.error()).toBe('');
      vi.advanceTimersByTime(5000);
      http.expectOne(`${nodesUrl}?local_node=700001`).flush(respuestaServidor('700001'));
      expect(component.grupos().every(grupo => grupo.servidorConectado)).toBe(true);
      expect(component.erroresServidor()['700001']).toBeUndefined();
      vi.advanceTimersByTime(5000);
      http.expectNone(`${nodesUrl}?local_node=700001`);
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('retries an unreachable primary without displaying its connection error', () => {
    vi.useFakeTimers();
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    try {
      const component = fixture.componentInstance;
      component.intervaloMs.set(0);
      fixture.detectChanges();
      const http = TestBed.inject(HttpTestingController);
      descubrirServidores(http);
      http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265', false));
      http.expectOne(`${nodesUrl}?local_node=700001`).flush(respuestaServidor('700001'));
      fixture.detectChanges();
      expect(component.error()).toBe('');
      expect(component.nodos().map(nodo => nodo.nodo_local)).toEqual(['700001']);
      expect((fixture.nativeElement as HTMLElement).querySelector('.allstarlink > .allstarlink-error')).toBeNull();
      expect((fixture.nativeElement as HTMLElement).textContent).not.toContain(component.erroresServidor()['616265']);
      vi.advanceTimersByTime(5000);
      http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
      expect(component.error()).toBe('');
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('times out a slow secondary without affecting primary data and cancels retries on destroy', () => {
    vi.useFakeTimers();
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    try {
      const component = fixture.componentInstance;
      component.intervaloMs.set(0);
      fixture.detectChanges();
      const http = TestBed.inject(HttpTestingController);
      descubrirServidores(http);
      const remote = http.expectOne(`${nodesUrl}?local_node=700001`);
      http.expectOne(`${nodesUrl}?local_node=616265`).flush(respuestaServidor('616265'));
      vi.advanceTimersByTime(30_000);
      expect(remote.cancelled).toBe(true);
      expect(component.error()).toBe('');
      expect(component.erroresServidor()['700001']).toContain('no respondió a tiempo');
      expect(component.nodos()).toHaveLength(1);
      fixture.destroy();
      vi.advanceTimersByTime(5000);
      http.expectNone(`${nodesUrl}?local_node=700001`);
      http.verify();
    } finally {
      fixture.destroy();
      vi.useRealTimers();
    }
  });

  it('queues a forced refresh only for servers already being queried and cancels active requests on destroy', () => {
    const fixture = TestBed.createComponent(AllstarlinkComponent);
    const component = fixture.componentInstance;
    component.intervaloMs.set(0);
    fixture.detectChanges();
    const http = TestBed.inject(HttpTestingController);
    descubrirServidores(http);
    const primary = http.expectOne(`${nodesUrl}?local_node=616265`);
    const remote = http.expectOne(`${nodesUrl}?local_node=700001`);
    component.cargar(true);
    descubrirServidores(http);
    http.expectNone(`${nodesUrl}?local_node=700001`);
    primary.flush(respuestaServidor('616265'));
    remote.flush(respuestaServidor('700001'));
    const refreshedPrimary = http.expectOne(`${nodesUrl}?local_node=616265`);
    const refreshedRemote = http.expectOne(`${nodesUrl}?local_node=700001`);
    fixture.destroy();
    expect(refreshedPrimary.cancelled).toBe(true);
    expect(refreshedRemote.cancelled).toBe(true);
    http.verify();
  });
});
