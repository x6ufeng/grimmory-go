import {TestBed} from '@angular/core/testing';
import {TranslocoService} from '@jsverse/transloco';
import {of} from 'rxjs';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';

import {AppLocaleService} from './app-locale.service';

describe('AppLocaleService', () => {
  const translocoService = {
    load: vi.fn(),
    setActiveLang: vi.fn(),
  };

  beforeEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
    translocoService.load.mockReset();
    translocoService.setActiveLang.mockReset();
    translocoService.load.mockReturnValue(of({}));

    TestBed.configureTestingModule({
      providers: [
        AppLocaleService,
        {provide: TranslocoService, useValue: translocoService},
      ],
    });
  });

  afterEach(() => {
    localStorage.clear();
    TestBed.resetTestingModule();
  });

  it('defaults the display locale to Simplified Chinese', () => {
    const service = TestBed.inject(AppLocaleService);

    expect(service.getDisplayLocale()).toBe('zh');
  });

  it('uses a supported stored display locale', () => {
    localStorage.setItem('appLocale', 'de');
    const service = TestBed.inject(AppLocaleService);

    expect(service.getDisplayLocale()).toBe('de');
  });

  it('ignores an unsupported stored display locale', () => {
    localStorage.setItem('appLocale', 'zz');
    const service = TestBed.inject(AppLocaleService);

    expect(service.getDisplayLocale()).toBe('zh');
  });

  it('maps Traditional Chinese browser and stored tags to zh-Hant', () => {
    localStorage.setItem('appLocale', 'zh-TW');
    const service = TestBed.inject(AppLocaleService);

    expect(service.getDisplayLocale()).toBe('zh-Hant');
  });

  it('loads, activates, and stores an applied locale', async () => {
    const service = TestBed.inject(AppLocaleService);

    await service.applyLocale('de');

    expect(translocoService.load).toHaveBeenCalledWith('de');
    expect(translocoService.setActiveLang).toHaveBeenCalledWith('de');
    expect(localStorage.getItem('appLocale')).toBe('de');
  });

  it('falls back to Simplified Chinese for unsupported applied locales', async () => {
    const service = TestBed.inject(AppLocaleService);

    await service.applyLocale('zz');

    expect(translocoService.load).toHaveBeenCalledWith('zh');
    expect(translocoService.setActiveLang).toHaveBeenCalledWith('zh');
    expect(localStorage.getItem('appLocale')).toBe('zh');
  });

  it('sets document language to zh-CN when applying Simplified Chinese', async () => {
    const service = TestBed.inject(AppLocaleService);

    await service.applyLocale('zh');

    expect(document.documentElement.lang).toBe('zh-CN');
  });
});
