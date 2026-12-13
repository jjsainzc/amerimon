import { Component, inject } from '@angular/core';
import { Router } from '@angular/router';
import { TranslationService } from '../../core/services/translation.service';
import { TranslatePipe } from '../../core/pipes/translate.pipe';
import { MarkdownViewerComponent } from '../../shared/markdown-viewer/markdown-viewer.component';

@Component({
  selector: 'app-asterisk-timeline',
  standalone: true,
  imports: [MarkdownViewerComponent, TranslatePipe],
  template: `
    <app-markdown-viewer
      [open]="true"
      presentation="page"
      [markdownUrl]="translationService.currentLang() === 'en' ? 'assets/docs/asterisk-timeline-en.md' : 'assets/docs/asterisk-timeline-es.md'"
      [title]="'CRONOLOGIA_ASTERISK' | translate"
      [eyebrow]="'DOCUMENTACION' | translate"
      (closed)="volver()" />
  `,
})
export class AsteriskTimelineComponent {
  protected readonly translationService = inject(TranslationService);
  private readonly router = inject(Router);

  protected volver(): void {
    void this.router.navigateByUrl('/allstarlink');
  }
}
