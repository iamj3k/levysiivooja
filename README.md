# Levysiivooja (SpaceSweeper)

Nopea, yhden tiedoston Windows-työkalu levytilan analysointiin, suurten tiedostojen löytämiseen, Windowsin asennettujen sovellusten hallintaan sekä pelilaunchereiden piilottamien pelien ja latausjäänteiden paljastamiseen.

## Ominaisuudet

- **Yleiskatsaus & Levyt**: Näyttää kaikki Windows-asemat (`C:\`, `D:\` jne.) ja nopeat tilansäästöt.
- **WinDirStat-tyylinen Levykartta (Treemap) + Kansiopuu**:
  - Interaktiivinen, värikoodattu squarified-levykartta tiedostotyypeittäin (pelitiedostot, videot, ISO/VHDX-levykuvat, arkistot, välimuistit jne.).
  - Kaksoisklikkaa kansiota syventyäksesi, selaa polkupalkilla ja poista kohteita turvallisesti roskakoriin.
- **Pelilauncherit & Piilotetut tilasyöpöt**:
  - **Steam**: lukee `libraryfolders.vdf` ja `appmanifest_*.acf` kaikilta asemilta, löytää asennetut pelit, **orvot kansiot** (`steamapps\common`), jumiin jääneet **`steamapps\downloading`** -lataukset, **`steamapps\workshop`** -modit, `shadercache`- ja `temp`-kansiot.
  - **Epic Games**: lukee `Manifests\*.item` ja `LauncherInstalled.dat`, paljastaa piilotetut **`.egstore\Pending` / `.egstore\bps`** -latausjäänteet, **`VaultCache`**-välimuistin sekä orvot Epic-kansiot.
  - **Muut launcherit**: Xbox / Microsoft Store (`XboxGames`), EA App / Origin, Ubisoft Connect, GOG Galaxy (`!Downloads`), Battle.net, Riot Games, Rockstar Games, Minecraft / CurseForge / Vortex / itch.io.
  - **Piilotetut välimuistit & virtuaalilevyt**: NVIDIA/AMD/DirectX shader-välimuistit, Windows Update -välimuisti, Temp, CrashDumps, Downloads sekä Docker/WSL2 `ext4.vhdx` -virtuaalilevyt.
- **Asennetut sovellukset (Windows)**:
  - Lukee 64-bit ja 32-bit rekisterin (HKLM, WOW6432Node, HKCU) sekä Microsoft Store (Appx) -sovellukset.
  - Laskee todellisen koon levyltä (korjaa Windowsin Asetukset-näkymän puuttuvat/virheelliset koot).
  - Yhden klikkauksen **Poista asennus** ja **Avaa kansio**.
- **Suurimmat tiedostot**: Suodatettava lista skannatun levyn suurimmista yksittäisistä tiedostoista.
- **Turvallisuus**: Poisto siirtää kohteet oletuksena Windowsin **roskakoriin** (`SHFileOperationW`), ja kriittiset järjestelmäpolut (`C:\Windows`, `System32`, aseman juuri jne.) on estetty.

## Käyttö Windowsilla

1. Kaksoisklikkaa `dist/Levysiivooja-windows-amd64.exe` (ei vaadi asennusta tai erillisiä kirjastoja).
2. Sovellus avautuu omaan työpöytäikkunaan (Microsoft Edge App-tilassa tai oletusselaimessa).
3. Kun suljet ikkunan (tai painat "Sulje sovellus"), taustaprosessi sammuu automaattisesti.

### Komentorivivaihtoehdot

```
Levysiivooja-windows-amd64.exe --demo          # Avaa esimerkkidatalla (turvallinen testaus)
Levysiivooja-windows-amd64.exe --port 8765     # Käytä tiettyä porttia
Levysiivooja-windows-amd64.exe --no-open       # Älä avaa ikkunaa automaattisesti
```

## Kääntäminen lähdekoodista

Vaatii Go 1.24+:

```bash
chmod +x build.sh
./build.sh
```
