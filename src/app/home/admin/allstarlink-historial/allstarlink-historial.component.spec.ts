import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { vi } from 'vitest';
import { AllstarlinkConnectionHistory } from '../../../core/models/allstarlink.model';
import { AllstarlinkService } from '../../../core/services/allstarlink.service';
import { TranslationService } from '../../../core/services/translation.service';
import { AllstarlinkHistorialComponent } from './allstarlink-historial.component';
import es from '../../../../../public/assets/i18n/es.json';

describe('History clipboard controls', () => {
  it('shows every node and paginates each group independently', () => {
    const records: AllstarlinkConnectionHistory[] = ['56502', '616262'].flatMap((local, group) =>
      Array.from({ length: 27 }, (_, index) => ({
        id: group * 100 + index, instance_id: 'test', local_node: local,
        remote_node: String(700000 + group * 100 + index), connection_type: 'iax',
        first_seen_at: '2026-10-24T12:00:00Z', last_seen_at: '2026-10-24T12:05:00Z',
        disconnected_at: '2026-10-24T12:05:00Z'
      }))
    );
    TestBed.configureTestingModule({
      imports: [AllstarlinkHistorialComponent],
      providers: [
        provideRouter([]), provideHttpClient(), provideHttpClientTesting(),
        { provide: AllstarlinkService, useValue: { listarHistorialConexiones: () => of({ status: 'success', data: records }) } }
      ]
    });
    const fixture = TestBed.createComponent(AllstarlinkHistorialComponent);
    try {
      fixture.detectChanges();
      const element: HTMLElement = fixture.nativeElement;
      const bodies = () => [...element.querySelectorAll<HTMLTableSectionElement>('.historial-tabla tbody')];
      expect(bodies()).toHaveLength(2);
      expect(bodies()[0].textContent).toContain('56502');
      expect(bodies()[1].textContent).toContain('616262');
      expect(bodies()[0].textContent).toContain('700000');
      expect(bodies()[1].textContent).toContain('700100');
      bodies()[0].querySelectorAll<HTMLButtonElement>('app-table-pagination button')[2].click();
      fixture.detectChanges();
      expect(bodies()[0].textContent).toContain('700025');
      expect(bodies()[0].textContent).not.toContain('700000');
      expect(bodies()[1].textContent).toContain('700100');

      element.querySelector<HTMLButtonElement>('.historial-todos-toggle')!.click();
      fixture.detectChanges();
      expect(element.querySelectorAll('.historial-tabla .historial-grupo')).toHaveLength(2);
      expect(element.querySelectorAll('.historial-tabla tbody tr:not(.historial-grupo)')).toHaveLength(0);
      element.querySelector<HTMLButtonElement>('.historial-tabla .historial-grupo-toggle')!.click();
      fixture.detectChanges();
      expect(bodies()[0].textContent).toContain('700025');
      expect(bodies()[1].textContent).not.toContain('700100');
      fixture.componentInstance.prepararImpresion();
      fixture.detectChanges();
      expect(bodies()[0].textContent).toContain('700000');
      expect(bodies()[1].textContent).toContain('700126');
      fixture.componentInstance.restaurarVista();
      fixture.componentInstance.buscar('700100');
      fixture.detectChanges();
      expect(bodies()).toHaveLength(1);
      expect(bodies()[0].textContent).toContain('616262');
    } finally {
      fixture.destroy();
    }
  });

  it('collapses each local node on desktop and mobile while preserving complete printing', () => {
    const connection: AllstarlinkConnectionHistory = {
      id: 1, instance_id: 'test', local_node: '56502', remote_node: '700001',
      connection_type: 'iax', first_seen_at: '2026-10-24T12:00:00Z',
      last_seen_at: '2026-10-24T12:05:00Z', disconnected_at: '2026-10-24T12:05:00Z'
    };
    TestBed.configureTestingModule({
      imports: [AllstarlinkHistorialComponent],
      providers: [
        provideRouter([]), provideHttpClient(), provideHttpClientTesting(),
        { provide: AllstarlinkService, useValue: { listarHistorialConexiones: () => of({
          status: 'success', data: [connection, { ...connection, id: 2, local_node: '616262', remote_node: '700002' }]
        }) } }
      ]
    });
    const fixture = TestBed.createComponent(AllstarlinkHistorialComponent);
    try {
      fixture.detectChanges();
      const element: HTMLElement = fixture.nativeElement;
      const button = element.querySelector<HTMLButtonElement>('.historial-tabla-wrap .historial-grupo-toggle')!;
      expect(button.getAttribute('aria-expanded')).toBe('true');
      button.click();
      fixture.detectChanges();
      expect(button.getAttribute('aria-expanded')).toBe('false');
      expect(element.querySelectorAll('.historial-tabla tbody tr:not(.historial-grupo)')).toHaveLength(1);
      expect(element.querySelectorAll('.historial-card')).toHaveLength(1);
      expect(element.querySelector('.historial-cards .historial-grupo-toggle')?.getAttribute('aria-expanded')).toBe('false');

      fixture.componentInstance.prepararImpresion();
      fixture.detectChanges();
      expect(element.querySelectorAll('.historial-tabla tbody tr:not(.historial-grupo)')).toHaveLength(2);
      fixture.componentInstance.restaurarVista();
      fixture.detectChanges();
      expect(element.querySelectorAll('.historial-card')).toHaveLength(1);
      element.querySelector<HTMLButtonElement>('.historial-cards .historial-grupo-toggle')!.click();
      fixture.detectChanges();
      expect(element.querySelectorAll('.historial-card')).toHaveLength(2);
    } finally {
      fixture.destroy();
    }
  });

  it('copies local and remote nodes, callsigns and IPs in desktop and mobile views without opening links', async () => {
    const connection: AllstarlinkConnectionHistory = {
      id: 1, instance_id: 'test', local_node: '616262', remote_node: '700001',
      connection_type: 'iax', remote_ip: '192.0.2.5', remote_callsign: 'HC1LNM',
      first_seen_at: '2026-10-24T12:00:00Z', last_seen_at: '2026-10-24T12:05:00Z',
      disconnected_at: '2026-10-24T12:05:00Z'
    };
    const list = vi.fn(() => of({ status: 'success', data: [connection] }));
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    try {
      TestBed.configureTestingModule({
        imports: [AllstarlinkHistorialComponent],
        providers: [
          provideRouter([]), provideHttpClient(), provideHttpClientTesting(),
          { provide: AllstarlinkService, useValue: { listarHistorialConexiones: list } }
        ]
      });
      const fixture = TestBed.createComponent(AllstarlinkHistorialComponent);
      fixture.detectChanges();
      const languageLoaded = TestBed.inject(TranslationService).loadLanguage('es');
      TestBed.inject(HttpTestingController).expectOne('./assets/i18n/es.json').flush(es);
      await languageLoaded;
      fixture.detectChanges();
      const element: HTMLElement = fixture.nativeElement;
      for (const view of ['.historial-tabla-wrap', '.historial-cards']) {
        const region = element.querySelector(view)!;
        for (const value of ['616262', '700001', 'HC1LNM', '192.0.2.5']) {
          const button = region.querySelector<HTMLButtonElement>(`[aria-label="Copiar ${value} al portapapeles"]`)!;
          expect(button).not.toBeNull();
          button.click();
          await fixture.whenStable();
          expect(writeText).toHaveBeenLastCalledWith(value);
        }
        expect(region.querySelector('a button, button button')).toBeNull();
      }
      expect(element.querySelector('.geoip-overlay')).toBeNull();
      expect(list).toHaveBeenCalledTimes(1);
    } finally {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
  });
});
