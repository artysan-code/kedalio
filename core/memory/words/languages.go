package words

// Languages is what is known of each language the core speaks, by code.
var Languages = map[string]Language{
	"en": {
		Common: `the an of to on for and or with my is are what who how where when which about`,
		Families: []Family{
			{Root: 3, Doubled: 3, Ends: "- s ed ing"},
			{Root: 4, Doubled: 4, Ends: "- s ed ing er ers ings"},
			{Root: 3, After: "sxzho", Ends: "- es"},
			{Root: 3, Ends: "e es ed ing er ers ings"},
			{Root: 2, Ends: "y ies ied"},
			{Root: 3, Ends: "y ies ied iage iages"},
			{Root: 5, Ends: "y ies e es ed ing"},
			{Root: 4, Ends: "y ies ic ics ical ically ist ists"},
			{Root: 4, Ends: "- ic ical ically ary aries"},
			{Root: 4, Ends: "- al als ally"},
			{Root: 5, Ends: "- y"},
			{Root: 4, Ends: "- ly ness liness"},
			{Root: 3, Ends: "- ful less fully ment ments"},
			{Root: 6, Ends: "- ion ions ive or ors"},
			{Root: 5, Ends: "e ion ions ive or ors ing ed es"},
			{Root: 4, Ends: "de des ded ding sion sions sive"},
			{Root: 5, Ends: "d ds ded ding sion sions sive"},
			{Root: 4, Ends: "t ts tted tting ssion ssions"},
			{Root: 5, Ends: "be bes bed bing ber bers ption ptions"},
			{Root: 4, Ends: "e ation ations able ing ed es al als"},
			{Root: 5, Ends: "- ation ations able ant ants ment ments"},
			{Root: 5, Doubled: 5, Ends: "- ence ences ent ents ance ances ency encies"},
			{Root: 5, Ends: "ent ents ence ences ency encies ently"},
			{Root: 5, Ends: "ant ants ance ances ancy ancies"},
			{Root: 4, Ends: "e es ed ing ance ances er ers"},
			{Root: 2, Ends: "f fe ves"},
			{Root: 4, Ends: "le ility ly"},
			{Root: 4, Ends: "e - ity ities"},
			{Root: 3, Ends: "e ety"},
			{Root: 4, Ends: "ise ize ised ized ises izes ising izing isation ization isations izations iser izer"},
			{Root: 3, Ends: "or our ors ours"},
		},
		Same: `child children
man men
woman women
person people
mouse mice
foot feet
tooth teeth
goose geese
buy bought
pay pays paid payment payments
send sent
go went gone
eat ate eaten
write wrote written
meet met
sell sells sold sale sales
bear born birth births birthday birthdays
speak spoke spoken
drive drove driven
choose chose chosen
break broke broken
teach taught
think thought
sleep slept
leave left
lose lost
make made
take took taken
give gave given
see saw seen
know knew known
fly flew flown flight
build built`,
		Apart: `universe university
universal university
sever several
import important
import importance
depart department
apart apartment
new news
base basement
organ organi
gener generous
general generation
count county
count country
part party
wand wander
numb number
corn corner
later lateral
even event
moment momentum
past paste
past pastor
post poster
inter interest
hosp hospice
hospital hospitality
mast master
station stationer
station stationary
commit committee
sign signal
person personnel
author authorit
secret secretar
plan plane
plan planet
plant planet
car care
star stare
bar bare
cap cape
hop hope
not note`,
	},
	"it": {
		Common: `il lo la i gli le un uno una di a da in con su per tra fra e ed o ma che chi cosa come dove quando quale quali mi ti ci si me te mio mia
			miei mie suo sua del dello della dei degli delle al allo alla ai agli alle dal dalla nel nella nei nelle sul sulla non ho ha sono dell all nell
			sull dall quell`,
		Families: []Family{
			{Root: 3, Ends: "a e"},
			{Root: 3, Ends: "o i"},
			{Root: 3, Ends: "e i"},
			{Root: 4, Ends: "a i"},
			{Root: 6, Ends: "a e i o"},
			{Root: 3, After: "cg", Ends: "o hi"},
			{Root: 3, After: "cg", Ends: "a he"},
			{Root: 6, After: "cg", Ends: "o a hi he i"},
			{Root: 4, After: "i", Ends: "o -"},
			{Root: 4, After: "cg", Ends: "ia e ie"},
			{Root: 3, Ends: "are", Weak: "o i a ano ino"},
			{Root: 3, Loose: 4, Ends: "are ato ata ati ate ando ava avo avano iamo ero era eranno erei arono azione azioni amento amenti atore atori atrice abile abili ante anti arsi arlo arla arli arle arci atura ature", Weak: "o i a ano ino"},
			{Root: 5, Ends: "- ico ica ici iche"},
			{Root: 3, Ends: "ere", Weak: "o e ono"},
			{Root: 3, Loose: 4, Ends: "ere uto uta uti ute endo eva evo evano iamo ono ete era eranno imento imenti itore itori ita ite enza enze ersi erlo erla erli", Weak: "o i e a ano"},
			{Root: 3, Loose: 4, Ends: "ire ito ita iti ite endo iva ivo ivano isco isci isce iscono iamo ono ira iranno iremo imento imenti izione izioni itore itori enza enze irsi irlo irla", Weak: "o i e a ano"},
			{Root: 3, Ends: "ente enti enza enze"},
			{Root: 4, Ends: "ante anti anza anze"},
			{Root: 4, Ends: "vere ve vono vendo zione zioni tto tta tti tte ttura"},
			{Root: 4, Ends: "ezza ezze", Weak: "o a i e"},
			{Root: 4, Ends: "co ca ci che chi chia chie"},
			{Root: 4, Ends: "ia ie ico ica ici iche icamente"},
			{Root: 4, Ends: "amente", Weak: "o a i e"},
			{Root: 4, Ends: "- mente"},
			{Root: 4, Ends: "e i mente ita"},
			{Root: 4, Ends: "ista isti iste", Weak: "e i a o"},
			{Root: 3, Ends: "o ini"},
		},
		Roots: []Roots{{"nuov ross ner bianc vecchi alt bass lung cort cald fredd bell brutt buon tutt altr prim ultim amic gatt zi nonn cugin figli ragazz bambin " +
			"spos malat stanc cert vuot pien apert chius gross piccol mort viv sicur sporc pulit maestr alunn impiegat medic uov dit bracci ginocchi pai " +
			"giall verd azzurr grigi dolc amar secc fresc quest quell propri stess", "o a i e hi he"}},
		Same: `andare vado vai va andiamo vanno andato andata
fare faccio fai fa facciamo fanno fatto fatta fatti
dire dico dice dicono detto
bere bevo beve bevono bevuto
venire vengo viene vengono venuto
volere voglio vuole vogliono voluto
potere posso puo possono potuto
dovere devo deve devono dovuto
scrivere scritto scritta scritti scritte scritture
leggere letto letta letti
prendere preso presa presi prese
mettere messo messi
aprire aperto aperta apertura
chiudere chiuso chiusa chiusura
rompere rotto rotta rotti
scegliere scelto scelta scelte
decidere deciso decisa decisione decisioni
spendere speso spesa spese
rispondere risposto risposta risposte
chiedere chiesto chiede richiesta richieste
morire morto morta
nascere nato nata
vedere visto vista
uscire esco esce escono uscito uscita
correre corro corre corso corsa corse
uomo uomini
usare uso usato usa usano utilizzo
unire unito unione
paio paia
mille mila`,
		Apart: `caso casa
casi casa
casi case
conto contea
corso corsa
mostra mostro
parte partito
parte partita
parte partite
parti partita
parti partite
partito partita
parte parto
mare mari
mare marito
mese messa
pesce pesca
rete reti`,
	},
	"es": {
		Common: `el la los las lo un una unos unas y e o u ni que como donde cuando cual cuales quien quienes cuanto cuanta cuantos cuantas por para con sin
			sobre de del al en a desde hasta entre hacia segun contra durante yo tu el ella nosotros ellos ellas usted ustedes me te se nos les le mi mis tus su sus
			nuestro nuestra es son era eran fue fueron ser estar esta estan estaba hay ha han he hemos habia tiene tienen puede puedo debe debo
			no si ya aun tambien muy mas menos este estos estas ese esa esos esas aquel esto eso porque pero alguien algo todo toda todos todas`,
		Families: []Family{
			{Root: 3, After: "aeiou", Ends: "- s"},
			{Root: 3, After: "bdfgjlmnrstxyz", Ends: "- es"},
			{Root: 2, Ends: "z ces"},
			{Root: 6, Ends: "o a os as"},
			{Root: 3, Ends: "ar", Weak: "o a as an e en es"},
			{Root: 3, Loose: 4, Ends: "ar amos aron aste ado ada ados adas ando aba aban abas are ara aran aria acion aciones ador adora adores amiento amientos able ables arse arlo arla arme", Weak: "o os a as an e en es"},
			{Root: 5, Ends: "- ico ica icos icas"},
			{Root: 3, Ends: "zar zo za zan zando zado zada zados zadas zacion zaciones zador ce ces cen"},
			{Root: 3, Ends: "car cando cado cada cacion caciones que ques quen", Weak: "co ca cas can"},
			{Root: 2, Ends: "gar gando gado gada gue gues guen", Weak: "go ga gas gan"},
			{Root: 5, After: "r", Ends: "- a es as"},
			{Root: 3, Ends: "ente entes encia encias"},
			{Root: 4, Ends: "ante antes ancia ancias"},
			{Root: 4, Ends: "eza ezas", Weak: "o a e os as es ar"},
			{Root: 4, Ends: "idad idades", Weak: "o a e os as es -"},
			{Root: 4, Ends: "le les ilidad"},
			{Root: 5, Ends: "bir be ben biendo to ta tos tas pcion pciones"},
			{Root: 4, Ends: "co ca cos cas quia"},
			{Root: 3, Ends: "er ir", Weak: "o a as an e en es i"},
			{Root: 3, Loose: 5, Ends: "er ir emos imos ido ida idos idas iendo ieron ia ian ias imiento imientos icion iciones edor edora edores idor erse irse erlo irlo", Weak: "o a as an e en es i"},
			{Root: 4, Ends: "ia ias ico ica icos icas icamente"},
			{Root: 4, Ends: "amente", Weak: "o a os as"},
			{Root: 4, Ends: "- mente"},
			{Root: 4, Ends: "ista istas", Weak: "e es a as o os"},
		},
		Roots: []Roots{{"nuev roj negr blanc viej alt baj larg cort buen mal amig gat hij herman abuel nin chic ti espos novi prim otr tod mism propi medic " +
			"pequen enferm cansad vaci llen abiert cerrad muert viv segur suci limpi maestr alumn amarill dulc sec fresc fri calient hermos bonit", "o a os as"}},
		Same: `ir voy va vamos van ido fui fue
hacer hago hace hacen hecho hizo
decir digo dice dicen dicho
tener tengo tiene tienen tuve tuvo
venir vengo viene vienen
poder puedo puede pueden pudo
preferir prefiero prefiere prefieren
nadar nado nada nadan nadando natacion
querer quiero quiere quieren
escribir escrito escrita
abrir abierto abierta apertura
romper roto rota
volver vuelto vuelta vuelve
poner pongo pone puesto puesta
ver visto vista
morir muerto muerta muere
dormir duermo duerme duermen dormia dormido durmio dormitorio
jugar juego juega juegan
pedir pido pide pedido
contar cuento cuenta cuentan
probar pruebo prueba pruebas
costar cuesta cuestan coste costo
almorzar almuerzo almuerza
cerrar cierro cierra cierran cierre
empezar empiezo empieza empiezan
pensar pienso piensa piensan
recordar recuerdo recuerda recuerdan
encontrar encuentro encuentra
leer leo lee leido lectura
hombre hombres
pan panes`,
		Apart: `marido mares
marido mar
partido parte
partida parte
cara caro
libro libra
puerto puerta
banco banca
cuento cuenta`,
	},
	"pt": {
		Common: `o a os as um uma uns umas e ou mas nem que como onde quando qual quais quem quanto quanta quantos quantas por para com sem sobre de do da
			dos das em no na nos nas ao aos num numa pelo pela pelos pelas desde ate entre contra durante eu tu ele ela nos eles elas voce voces me te se lhe lhes
			meu minha meus minhas teu tua seu sua seus suas nosso nossa e sao era eram foi foram ser estar esta estao estava ha tem tenho pode posso deve devo
			nao sim ja ainda tambem muito mais menos este esta estes estas esse essa isso isto aquele porque alguem algo todo toda todos todas`,
		Families: []Family{
			{Root: 3, After: "aeiou", Ends: "- s"},
			{Root: 3, After: "nrsz", Ends: "- es"},
			{Root: 2, Ends: "ao oes"},
			{Root: 2, Ends: "ao aos"},
			{Root: 3, Ends: "ao aes"},
			{Root: 2, After: "eiou", Ends: "m ns"},
			{Root: 3, After: "aeou", Ends: "l is"},
			{Root: 3, Ends: "il eis is"},
			{Root: 6, Ends: "o a os as"},
			{Root: 3, Ends: "ar", Weak: "o a as am e em es"},
			{Root: 3, Loose: 4, Ends: "ar amos aram aste ado ada ados adas ando ava avam ou ei arei ara aria acao acoes ador adora adores amento amentos avel aveis", Weak: "o os a as am e em es"},
			{Root: 5, Ends: "- ico ica icos icas"},
			{Root: 3, Ends: "car cando cado cada cacao cacoes que quem quei", Weak: "co ca cam"},
			{Root: 2, Ends: "gar gando gado gada gue guem guei", Weak: "go ga gam"},
			{Root: 3, Ends: "jar jo ja jam jando jado gem gens"},
			{Root: 4, Ends: "dir de dem dido dindo sao soes"},
			{Root: 4, Ends: "z zes cidade"},
			{Root: 4, Ends: "vel veis bilidade"},
			{Root: 3, Ends: "er ir", Weak: "o a as am e em es i"},
			{Root: 3, Loose: 5, Ends: "er ir emos imos ido ida idos idas endo indo eu iu eram iram ia iam imento imentos icao icoes edor edora edores idor", Weak: "o a as am e em es i"},
			{Root: 4, Ends: "ia ias ico ica icos icas icamente"},
			{Root: 4, Ends: "amente", Weak: "o a os as"},
			{Root: 4, Ends: "- mente"},
			{Root: 4, Ends: "ista istas", Weak: "e es a as o os"},
		},
		Roots: []Roots{{"nov velh pret branc vermelh alt baix long curt amig gat filh menin tod outr mesm propri espos medic noiv ti prim net alun " +
			"pequen doent cansad vazi chei abert fechad mort viv segur suj limp amarel doc sec fresc fri quent bonit", "o a os as"}},
		Same: `ir vou vai vamos vao fui foi
fazer faco faz fazem feito fez
dizer digo diz dizem dito
ter tenho tem tinha
vir venho vem veio
poder posso pode podem
querer quero quer querem
escrever escrito escrita
abrir aberto aberta
ver visto vista
morrer morto morta
dormir durmo dorme
pedir peco pede pedido
perder perco perde perdido
ouvir ouco ouve
ler leio le lido leitura
sair saio sai saida
nadar nado nada nadam nadando natacao
pagar pago paga pagamento
pao paes
mao maos
cao caes
irmao irma irmaos irmas
bom boa bons boas
homem homens
avo avos`,
		Apart: `partido parte
partida parte
porto porta
caro cara
conto conta
marido mar`,
	},
	"fr": {
		Common: `le la les l un une des du de d et ou mais donc car ni que qu qui quoi dont ou quand comment pourquoi quel quelle quels quelles combien
			a au aux en dans par pour sur sous avec sans chez vers entre depuis pendant avant apres contre selon je j tu il elle on nous vous ils elles me m te t se s
			mon ma mes ton ta tes son sa ses notre nos votre vos leur leurs est sont etait etaient etre ai as avons avez ont avait avaient sera
			c ce cet cette ces ca cela ne n pas plus moins tres aussi deja encore y si tout toute tous toutes peut peux doit dois faut fait`,
		Families: []Family{
			{Root: 3, After: "abcdefghijklmnopqrtuvwy", Ends: "- s"},
			{Root: 3, After: "u", Ends: "- x"},
			{Root: 5, Doubled: 5, Ends: "- e es s"},
			{Root: 3, Ends: "al aux ale ales"},
			{Root: 3, Ends: "ail aux"},
			{Root: 3, Doubled: 3, Ends: "er", Weak: "e es ent a ai as ez ons ant ait ais ee ees"},
			{Root: 4, Ends: "er ons ez ant ait aient ais iez era eront erai ation ations aison aisons ure ures ement ements eur eurs euse euses able ables age ages ee ees", Weak: "e es ent a ai as"},
			{Root: 4, Ends: "ier iage iages", Weak: "ie ies"},
			{Root: 4, Ends: "erer ere eres erent erence erences"},
			{Root: 3, After: "g", Ends: "er eons eant eait eaient eais", Weak: "e es ent ez"},
			{Root: 2, Ends: "yer yons yez yant ye ie ies ient iement iements"},
			{Root: 5, Ends: "er ion ions", Weak: "e es"},
			{Root: 4, Ends: "der de des dent dons sion sions"},
			{Root: 4, Ends: "ir ons ez ent ant ait aient issons issez issent issant issait ira iront i ie ies is it issement issements ition itions"},
			{Root: 4, After: "dtpv", Ends: "re ons ez ent u ue us ues ant ait eur eurs ra ront", Weak: "- s"},
			{Root: 4, Ends: "ie ies ique iques iquement"},
			{Root: 4, Ends: "aire aires iste istes"},
			{Root: 3, Ends: "eux euse euses"},
			{Root: 3, Ends: "if ive ifs ives"},
			{Root: 4, Ends: "ier iere iers ieres"},
			{Root: 4, Ends: "eur eurs rice rices"},
			{Root: 4, Ends: "- ment"},
			{Root: 4, Ends: "- e ement"},
			{Root: 4, Ends: "iste istes", Weak: "e es -"},
		},
		Roots: []Roots{{"noir vert bleu haut lourd fort froid chaud ami grand petit cousin blond brun gris nu dur sur clair plein seul mort vivant content voisin marie", "- e s es"}},
		Same: `aller vais va vont alle
faire fais fait font faite
dire dit dis disent
avoir ai avons ont eu
venir viens vient venu
pouvoir peux peut peuvent
vouloir veux veut veulent
devoir dois doit doivent
prendre prends prend prennent pris prise
mettre mets met mis mise
ecrire ecris ecrit ecrite ecriture
lire lis lit lu lecture
boire bois boit bu boisson boissons
voir vois voit vu vue
ouvrir ouvre ouvert ouverte ouverture
payer paie paye paiement paiements
envoyer envoie envoi envois
essayer essaie essai essais
acheter achete achat achats
appeler appelle appel appels
choisir choix
vendre vend vendu vendue vente ventes
blanc blanche blancs blanches
bon bonne bons bonnes
gros grosse grosses
bas basse basses
gras grasse grasses
gentil gentille gentils gentilles
quel quelle quels quelles
net nette nets nettes
muet muette muets muettes
sec seche
frais fraiche
long longue longs longues
beau belle beaux belles
nouveau nouvelle nouveaux nouvelles
vieux vieille
doux douce
oeil yeux
monsieur messieurs
madame mesdames
naitre nait ne nee nes nees naissance naissances
travail travailler travaille travaux`,
		Apart: `port porte
porte portable
cour course
cours course
point pointe
poste poster
appart appartement
depart departement
compte comte
marche marchand
port portable`,
	},
	"de": {
		Common: `der die das den dem des ein eine einen einem einer eines und oder aber doch denn weil wenn als wie wo wohin woher wer wen wem wessen was wann warum
			welche welcher welches welchen welchem ich du er sie es wir ihr mich dich sich uns euch mir dir ihm ihn ihnen mein meine meinen meinem meiner dein deine sein seine
			unser unsere von zu zum zur mit ohne fur gegen bei beim nach vor uber unter auf an am im in ins aus bis durch um seit wahrend zwischen neben hinter
			ist sind war waren bin bist wird werden wurde wurden hat haben habe hatte hatten kann konnen muss mussen soll sollen will wollen darf durfen
			nicht kein keine keinen noch schon auch nur sehr mehr hier da dort dies diese dieser dieses diesen jetzt so man etwas alle alles`,
		Families: []Family{
			{Root: 3, Ends: "- e en es s"},
			{Root: 4, Ends: "um en"},
			{Root: 3, Ends: "er re ren rer res rem"},
			{Root: 3, Ends: "el le len ler les lem"},
			{Root: 4, Ends: "- igkeit igkeiten"},
			{Root: 4, Ends: "ieren iert atur aturen"},
			{Root: 4, After: "rl", Ends: "n te ten ung ungen", Weak: "e t st"},
			{Root: 3, After: "e", Ends: "- n"},
			{Root: 4, After: "lr", Ends: "- n"},
			{Root: 5, Ends: "- e en er es em ere eren ste sten"},
			{Root: 3, Ends: "en ung ungen te ten test end ende enden", Weak: "e t st et"},
			{Root: 4, Ends: "en ung ungen te ten end ende enden er ern erin erinnen bar", Weak: "e t st et"},
			{Root: 4, Ends: "ie ien isch ische ischen ischer isches ischem iker ikerin ikern"},
			{Root: 4, Ends: "ier iern ierin ierinnen isch ische ischen ischer isches"},
			{Root: 4, Ends: "- in innen"},
			{Root: 4, Ends: "- lich liche lichen licher liches"},
			{Root: 4, Ends: "- heit heiten keit keiten"},
			{Root: 4, Ends: "- ig ige igen iger iges"},
			{Root: 5, Ends: "ieren iert ierung ierungen iere ierte ierten", Weak: "- e"},
		},
		Prefix: "ge",
		Roots: []Roots{
			{"neu alt gut rot jung lang kurz blau grun weiss gross klein kalt warm schwarz krank frei voll leer tot", "- e en er es em ere"},
			{"kind bild buch land rad kleid mann wort blatt glas dach loch dorf schloss feld geld lied licht tuch fach amt huhn brett nest wald rand geist " +
				"gesicht gehalt mitglied schwert volk bad grab gut haus kraut maul schild", "- er ern es"},
		},
		Same: `gehen gehe geht ging gegangen
essen esse isst ass gegessen
trinken trinkt trank getrunken getrank getranke
fahren fahre fahrt fuhr gefahren
sehen sehe sieht sah gesehen
lesen lese liest las gelesen
schreiben schreibt schrieb geschrieben
nehmen nehme nimmt nahm genommen
geben gebe gibt gab gegeben
kommen kommt kam gekommen
finden findet fand gefunden
sprechen spricht sprach gesprochen
treffen trifft traf getroffen
schlafen schlaft schlief geschlafen
helfen hilft half geholfen hilfe
bringen bringt brachte gebracht
denken denkt dachte gedacht
verlieren verliert verlor verloren
fliegen fliegt flog geflogen flug fluge
ei eier
zahlen zahle zahlt zahlung zahlungen bezahlen bezahle bezahlt bezahlung bezahlungen
gebaren geboren geburt geburten geburtstag geburtstage
ziehen ziehe zieht zog gezogen umziehen umzug umzuge
giessen giesse giesst goss gegossen
arzt arzte arztin arztinnen
haus hauser hausern`,
		Apart: `reis reise
messe messer
leite leiter
wand wander
karte karten
stand stande
buch buche
bank banke`,
	},
}
