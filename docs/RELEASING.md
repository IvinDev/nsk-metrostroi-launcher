# Выпуск обновлений

## Новая версия лаунчера

1. Обновите `news` в `manifest/manifest.json` (по желанию).
2. Поставьте тег и запушьте его:
   ```
   git tag v1.0.1
   git push origin v1.0.1
   ```
3. GitHub Actions (`.github/workflows/release.yml`) соберёт `NSKMetro.exe`, посчитает `NSKMetro.exe.sha256` и создаст релиз.
4. Лаунчеры у игроков при следующем запуске увидят новую версию (GitHub API `releases/latest`) и предложат обновиться в «Настройках»: exe скачивается рядом, проверяется по sha256 и подменяет текущий.

Версия берётся из тега (`v1.0.1` → `1.0.1`); локальная сборка — `./build.ps1 -Version 1.0.1`.

## Garry's Mod обновился — новый патч

1. Портируйте патч на новую сборку (рецепты и `remap.py` — в форке gmod483k, см. его README-PUBLIC.md).
2. Положите `.glp` в `manifest/patches/` и в `internal/patchset/patches/` (встроенный — для игроков без сети).
3. Добавьте запись в `patches` манифеста:
   ```json
   { "name": "2027-01-15-public", "url": "https://raw.githubusercontent.com/<owner>/<repo>/main/manifest/patches/2027-01-15-public.glp",
     "sha256": "<sha256 файла>", "note": "Garry's Mod public, build NNNN" }
   ```
   sha256: `(Get-FileHash file.glp).Hash.ToLower()`.
4. Закоммитьте в `main`. Лаунчеры скачают патч при следующем запуске и сами обновят копию игры (статус «sync»). Новый exe для этого не нужен.
5. Обновите сервер до той же сборки и тем же патчем.

Пока патча нет, у игроков копия остаётся на старой сборке (статус «stale») — сервер держите на ней же.

## Новая версия карты

1. Загрузите `.bsp` в релиз (например, тег `map-v8`, ассет `gm_..._v8.bsp`).
2. В `maps` манифеста — `name`, `title`, `url` ассета, `sha256`, `size`.
3. Новость в `news`.

## Фотографии

Список и подписи — `tools/make_credits.py` (метаданные Commons сохраняются загрузчиком); он пишет `frontend/dist/js/photos.js` и таблицу для `CREDITS.md`. При замене фото обновите оба.
