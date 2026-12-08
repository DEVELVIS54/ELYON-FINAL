# Elyon — application Android

Service natif Kotlin (réseau, cryptographie, presse-papiers, notifications) et interface Flutter (affichage seulement). Synchronise le presse-papiers et les fichiers avec Elyon sur le PC, en pair-à-pair chiffré, sans cloud ni compte.

Documentation : `docs/modules/android.md`.

```
flutter analyze
flutter test
android\gradlew :app:testDebugUnitTest
flutter build apk --release --split-per-abi --obfuscate --split-debug-info=build/symbols
```
