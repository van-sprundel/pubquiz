Ik zoek een webapp voor het hosten van een live quiz (naast een Zoom-stream).
De app heeft twee kanten: deelnemer en host (beheerder).

Belangrijkste eis m.b.t. latency:
Er mag vertraging zitten tussen het moment dat de host op een knop klikt en het moment dat de vraag bij deelnemers zichtbaar wordt, maar alle deelnemers moeten de vraag exact gelijktijdig te zien krijgen.
Onderlinge verschillen tussen deelnemers zijn niet acceptabel.

Met andere woorden:
5–10 seconden vertraging is prima, zolang:

-	iedereen dezelfde vraag krijgt
-	iedereen die vraag op hetzelfde moment ziet
-	niemand voor- of achterloopt op anderen

Deelnemer (team)

-	Deelnemer logt in met een unieke teamcode (teamnaam is vooraf gekoppeld).
-	Na inloggen ziet de deelnemer een wachtscherm of de actieve vraag.
-	Deelnemer ziet altijd precies één actieve vraag.

Wanneer een nieuwe vraag wordt gestart:

-	de vraag wordt pas zichtbaar wanneer het systeem deze collectief vrijgeeft,
-	niet per deelnemer afzonderlijk.
-	Deelnemer kan één antwoord per vraag insturen.
-	Antwoord kan aangepast worden totdat de host de vraag sluit.
-	Na sluiten wordt het antwoord vergrendeld.
-	Deelnemer ziet geen scores.
-	Bij reconnect met dezelfde code keert de deelnemer terug naar de actuele vraag.

Host (beheerder)

-	Host logt in via een aparte beheerdersingang.
-	Host kan een quiz aanmaken en volledig voorbereiden.
-	Host kan teams aanmaken en codes uitdelen.
-	Host kan vragen beheren.
-	Host start, sluit en wisselt vragen.

Live quiz flow (host)

-	Host klikt op “start vraag”.
-	Het systeem zet de vraag in een pending state.
-	Na eventuele vertraging wordt de vraag in één keer voor alle deelnemers tegelijk actief.
-	Host sluit de vraag.
-	Host klikt op “volgende vraag”.
-	De volgende vraag wordt opnieuw synchroon voor alle deelnemers zichtbaar.

Het systeem moet voorkomen dat:

-	deelnemers verschillende actieve vragen zien
-	deelnemers eerder of later schakelen dan anderen

Antwoorden & scoring (host)

-	Bij het aanmaken van een vraag stelt de host een puntwaarde in per vraag (1 t/m 5 punten).
-	Host ziet per vraag een overzichtelijk raster met alle teams en hun antwoorden.
-	Host kan per antwoord aangeven:
correct
fout
deels correct
-	Bij correct wordt automatisch het volledige puntenaantal van de vraag toegekend.
-	Bij fout wordt 0 punten toegekend.
-	Bij deels correct kan de host handmatig een puntwaarde invoeren:
-	elk getal tussen 0 en de maximale puntwaarde van de vraag
-	decimalen zijn toegestaan (bijv. 0,5 of 1,5).
-	Scores worden automatisch opgeteld per team.
-	Het scoreboard is alleen zichtbaar voor de host, tenzij expliciet vrijgegeven.

Historie

-	Host kan alle eerdere vragen en antwoorden blijven bekijken.
-	Ook nadat de quiz is doorgeschakeld naar volgende vragen.
-	Historische data is niet zichtbaar voor deelnemers.

Technische randvoorwaarden

-	Gedeelde, centrale quiz-state (bijv. “actieve vraag = X”).
-	Deelnemers volgen altijd die centrale state.
-	Betrouwbaarheid en synchronisatie zijn belangrijker dan directe snelheid.
-	Geschikt voor live gebruik zonder handmatige correcties.
