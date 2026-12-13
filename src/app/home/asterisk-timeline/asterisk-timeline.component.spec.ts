import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter } from '@angular/router';
import { signal } from '@angular/core';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { TranslationService } from '../../core/services/translation.service';
import { MarkdownViewerComponent } from '../../shared/markdown-viewer/markdown-viewer.component';
import { AsteriskTimelineComponent } from './asterisk-timeline.component';

describe('AsteriskTimelineComponent', () => {
  const currentLang = signal('es');
  let http: HttpTestingController;

  beforeEach(async () => {
    currentLang.set('es');
    await TestBed.configureTestingModule({
      imports: [AsteriskTimelineComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        {
          provide: TranslationService,
          useValue: { currentLang, revision: signal(0), translate: (key: string) => key },
        },
      ],
    }).compileComponents();
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('loads the timeline in the selected language', async () => {
    const fixture = TestBed.createComponent(AsteriskTimelineComponent);
    fixture.detectChanges();

    const viewer = fixture.debugElement.query(By.directive(MarkdownViewerComponent))
      .componentInstance as MarkdownViewerComponent;
    expect(viewer.markdownUrl).toBe('assets/docs/asterisk-timeline-es.md');
    http.expectOne(request => request.url.endsWith('/assets/docs/asterisk-timeline-es.md'))
      .flush('# Cronología de Asterisk');
    await fixture.whenStable();

    currentLang.set('en');
    fixture.detectChanges();

    expect(viewer.markdownUrl).toBe('assets/docs/asterisk-timeline-en.md');
    http.expectOne(request => request.url.endsWith('/assets/docs/asterisk-timeline-en.md'))
      .flush('# Asterisk Version Timeline');
    await fixture.whenStable();
  });
});
