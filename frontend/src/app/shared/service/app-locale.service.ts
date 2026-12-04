import {DOCUMENT, isPlatformBrowser} from '@angular/common';
import {Service, inject, PLATFORM_ID} from '@angular/core';
import {TranslocoService} from '@jsverse/transloco';
import {firstValueFrom} from 'rxjs';
import {AVAILABLE_LANGS} from '../../core/config/transloco-loader';

const DEFAULT_LOCALE = 'zh';
const STORAGE_KEY = 'appLocale';

@Service()
export class AppLocaleService {
  private readonly translocoService = inject(TranslocoService);
  private readonly document = inject(DOCUMENT);
  private readonly platformId = inject(PLATFORM_ID);

  getDisplayLocale(): string {
    if (isPlatformBrowser(this.platformId)) {
      const stored = localStorage.getItem(STORAGE_KEY);
      const fromStore = this.normalize(stored);
      if (fromStore) {
        return fromStore;
      }
      const fromBrowser = this.preferTraditionalFromBrowser();
      if (fromBrowser) {
        return fromBrowser;
      }
    }
    return DEFAULT_LOCALE;
  }

  async applyLocale(locale: string | null | undefined): Promise<void> {
    const nextLocale = this.normalize(locale) ?? this.getDisplayLocale();
    await firstValueFrom(this.translocoService.load(nextLocale));
    this.translocoService.setActiveLang(nextLocale);
    if (isPlatformBrowser(this.platformId)) {
      localStorage.setItem(STORAGE_KEY, nextLocale);
    }
    this.document.documentElement.lang = this.htmlLang(nextLocale);
  }

  private preferTraditionalFromBrowser(): string | null {
    if (!isPlatformBrowser(this.platformId) || !globalThis.navigator) {
      return null;
    }
    const candidates = [...(globalThis.navigator.languages ?? []), globalThis.navigator.language];
    for (const candidate of candidates) {
      const normalized = this.normalize(candidate);
      if (normalized === 'zh-Hant') {
        return 'zh-Hant';
      }
    }
    return null;
  }

  private normalize(locale: string | null | undefined): string | null {
    if (!locale) {
      return null;
    }
    const trimmed = locale.trim().replaceAll('_', '-');
    if (AVAILABLE_LANGS.includes(trimmed)) {
      return trimmed;
    }
    const lower = trimmed.toLowerCase();
    if (lower === 'zh-cn' || lower === 'zh-sg' || lower === 'zh-hans' || lower === 'zh') {
      return 'zh';
    }
    if (lower.startsWith('zh-tw') || lower.startsWith('zh-hk') || lower.startsWith('zh-mo') || lower.startsWith('zh-hant')) {
      return 'zh-Hant';
    }
    const base = trimmed.split('-')[0];
    if (AVAILABLE_LANGS.includes(base)) {
      return base;
    }
    return null;
  }

  private htmlLang(locale: string): string {
    if (locale === 'zh') {
      return 'zh-CN';
    }
    return locale;
  }
}
