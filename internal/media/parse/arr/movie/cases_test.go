// Code generated from the NUnit [TestCase] data of Radarr (GPL-3.0):
// src/NzbDrone.Core.Test/ParserTests/{ParserFixture,CrapParserFixture,EditionParserFixture,
// NormalizeTitleFixture,SlugParserFixture,UrlFixture}.cs, commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e.
// Variable names are <Fixture><TestMethod>; each row holds the test method arguments.

package movie

var ParserShouldParseMovieTitle = [][]any{
	{"The.Movie.from.U.N.C.L.E.2015.1080p.BluRay.x264-SPARKS", "The Movie from U.N.C.L.E."},
	{"1776.1979.EXTENDED.720p.BluRay.X264-AMIABLE", "1776"},
	{"MY MOVIE (2016) [R][Action, Horror][720p.WEB-DL.AVC.8Bit.6ch.AC3].mkv", "MY MOVIE"},
	{"R.I.P.D.2013.720p.BluRay.x264-SPARKS", "R.I.P.D."},
	{"V.H.S.2.2013.LIMITED.720p.BluRay.x264-GECKOS", "V.H.S. 2"},
	{"This Is A Movie (1999) [IMDB #] <Genre, Genre, Genre> {ACTORS} !DIRECTOR +MORE_SILLY_STUFF_NO_ONE_NEEDS ?", "This Is A Movie"},
	{"We Are the Movie!.2013.720p.H264.mkv", "We Are the Movie!"},
	{"(500).Days.Of.Movie.(2009).DTS.1080p.BluRay.x264.NLsubs", "(500) Days Of Movie"},
	{"To.Live.and.Movie.in.L.A.1985.1080p.BluRay", "To Live and Movie in L.A."},
	{"A.I.Artificial.Movie.(2001)", "A.I. Artificial Movie"},
	{"A.Movie.Name.(1998)", "A Movie Name"},
	{"www.Torrenting.com - Movie.2008.720p.X264-DIMENSION", "Movie"},
	{"www.5MovieRulz.tc - Movie (2000) Malayalam HQ HDRip - x264 - AAC - 700MB.mkv", "Movie"},
	{"Movie: The Movie World 2013", "Movie: The Movie World"},
	{"Movie.The.Final.Chapter.2016", "Movie The Final Chapter"},
	{"Der.Movie.James.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", "Der Movie James"},
	{"Movie.German.DL.AC3.Dubbed..BluRay.x264-PsO", "Movie"},
	{"Valana la Movie TRUEFRENCH BluRay 720p 2016 kjhlj", "Valana la Movie"},
	{"Mission Movie: Rogue Movie (2015)�[XviD - Ita Ac3 - SoftSub Ita]azione, spionaggio, thriller *Prima Visione* Team mulnic Tom Cruise", "Mission Movie: Rogue Movie"},
	{"Movie.Movie.2000.FRENCH..BluRay.-AiRLiNE", "Movie Movie"},
	{"My Movie 1999 German Bluray", "My Movie"},
	{"Leaving Movie by Movie (1897) [DVD].mp4", "Leaving Movie by Movie"},
	{"Movie.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie"},
	{"Movie.Title.Imax.2018.1080p.AMZN.WEB-DL.DD5.1.H.264-NTG", "Movie Title"},
	{"World.Movie.Z.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z"},
	{"World.Movie.Z.2.EXTENDED.2013.German.DL.1080p.BluRay.AVC-XANOR", "World Movie Z 2"},
	{"G.I.Movie.Movie.2013.THEATRiCAL.COMPLETE.BLURAY-GLiMMER", "G.I. Movie Movie"},
	{"www.Torrenting.org - Movie.2008.720p.X264-DIMENSION", "Movie"},
	{"Fear Street 1994 (2021) 1080p WEBRip 5.1 x264 -YTS", "Fear Street 1994"},
	{"Blade Runner 2049 (2017) 1080p BluRay x264-RlsGrp", "Blade Runner 2049"},
	{"Wonder Woman 1984 (2020) WEBDL-2160p.mkv", "Wonder Woman 1984"},
	{"The.French.Movie.2013.720p.BluRay.x264 - ROUGH[PublicHD]", "The French Movie"},
	{"The.Good.German.2006.720p.BluRay.x264-RlsGrp", "The Good German"},
}

var ParserShouldParseAnimeMovieTitle = [][]any{
	{"[MTBB] Kimi no Na wa. (2016) v2 [97681524].mkv", "Kimi no Na wa", "MTBB", 2016},
	{"[sam] Toward the Terra (1980) [BD 1080p TrueHD].mkv", "Toward the Terra", "sam", 1980},
	{"[Inka-Subs] Rokudenashi Blues 1993 (1993) [VHS]", "Rokudenashi Blues 1993", "Inka-Subs", 1993},
}

var ParserShouldParseAnimeMovieTitleWithoutYear = [][]any{
	{"[Arid] Cowboy Bebop - Knockin' on Heaven's Door v2 [00F4CDA0].mkv", "Cowboy Bebop - Knockin' on Heaven's Door", "Arid"},
	{"[Baws] Evangelion 1.11 - You Are (Not) Alone v2 (1080p BD HEVC FLAC) [BF42B1C8].mkv", "Evangelion 1 11 - You Are (Not) Alone", "Baws"},
	{"[Arid] 5 Centimeters per Second (BDRip 1920x1080 Hi10 FLAC) [FD8B6FF2].mkv", "5 Centimeters per Second", "Arid"},
	{"[Baws] Evangelion 2.22 - You Can (Not) Advance (1080p BD HEVC FLAC) [56E7A5B8].mkv", "Evangelion 2 22 - You Can (Not) Advance", "Baws"},
	{"[sam] Goblin Slayer - Goblin's Crown [BD 1080p FLAC] [CD298D48].mkv", "Goblin Slayer - Goblin's Crown", "sam"},
	{"[Kulot] Violet Evergarden Gaiden Eien to Jidou Shuki Ningyou [Dual-Audio][BDRip 1920x804 HEVC FLACx2] [91FC62A8].mkv", "Violet Evergarden Gaiden Eien to Jidou Shuki Ningyou", "Kulot"},
}

var ParserShouldParseGermanMovie = [][]any{
	{"Movie.Aufbruch.nach.Pandora.Extended.2009.German.DTS.720p.BluRay.x264-SoW", "Movie Aufbruch nach Pandora", "Extended", 2009},
	{"Drop.Movie.1994.German.AC3D.DL.720p.BluRay.x264-KLASSiGERHD", "Drop Movie", "", 1994},
	{"Kick.Movie.2.2013.German.DTS.DL.720p.BluRay.x264-Pate", "Kick Movie 2", "", 2013},
	{"Movie.Hills.2019.German.DL.AC3.Dubbed.1080p.BluRay.x264-muhHD", "Movie Hills", "", 2019},
	{"96.Hours.Movie.3.EXTENDED.2014.German.DL.1080p.BluRay.x264-ENCOUNTERS", "96 Hours Movie 3", "EXTENDED", 2014},
	{"Movie.War.Q.EXTENDED.CUT.2013.German.DL.1080p.BluRay.x264-HQX", "Movie War Q", "EXTENDED CUT", 2013},
	{"Sin.Movie.2005.RECUT.EXTENDED.German.DL.1080p.BluRay.x264-DETAiLS", "Sin Movie", "RECUT EXTENDED", 2005},
	{"2.Movie.in.L.A.1996.GERMAN.DL.720p.WEB.H264-SOV", "2 Movie in L.A.", "", 1996},
	{"8.2019.GERMAN.720p.BluRay.x264-UNiVERSUM", "8", "", 2019},
	{"Life.Movie.2014.German.DL.PAL.DVDR-ETM", "Life Movie", "", 2014},
	{"Joe.Movie.2.EXTENDED.EDITION.2015.German.DL.PAL.DVDR-ETM", "Joe Movie 2", "EXTENDED EDITION", 2015},
	{"Movie.EXTENDED.2011.HDRip.AC3.German.XviD-POE", "Movie", "EXTENDED", 2011},
	{"Movie.Klasse.von.1999.1990.German.720p.HDTV.x264-NORETAiL", "Movie Klasse von 1999", "", 1990},
	{"Movie.Squad.2016.EXTENDED.German.DL.AC3.BDRip.x264-hqc", "Movie Squad", "EXTENDED", 2016},
	{"Movie.and.Movie.2010.Extended.Cut.German.DTS.DL.720p.BluRay.x264-HDS", "Movie and Movie", "Extended Cut", 2010},
	{"Der.Movie.James.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", "Der Movie James", "", 1998},
	{"Der.Movie.Eine.Unerwartete.Reise.Extended.German.720p.BluRay.x264-EXQUiSiTE", "Der Movie Eine Unerwartete Reise", "Extended", 0},
	{"Movie.Weg.des.Kriegers.EXTENDED.German.720p.BluRay.x264-EXQUiSiTE", "Movie Weg des Kriegers", "EXTENDED", 0},
	{"Die.Unfassbaren.Movie.Name.EXTENDED.German.DTS.720p.BluRay.x264-RHD", "Die Unfassbaren Movie Name", "EXTENDED", 0},
	{"Die Unfassbaren Movie Name EXTENDED German DTS 720p BluRay x264-RHD", "Die Unfassbaren Movie Name", "EXTENDED", 0},
	{"Passengers.German.DL.AC3.Dubbed..BluRay.x264-PsO", "Passengers", "", 0},
	{"Das.A.Team.Der.Film.Extended.Cut.German.720p.BluRay.x264-ANCIENT", "Das A Team Der Film", "Extended Cut", 0},
	{"Cars.2.German.DL.720p.BluRay.x264-EmpireHD", "Cars 2", "", 0},
	{"Die.fantastische.Reise.des.Dr.Dolittle.2020.German.DL.LD.1080p.WEBRip.x264-PRD", "Die fantastische Reise des Dr. Dolittle", "", 2020},
	{"Der.Film.deines.Lebens.German.2011.PAL.DVDR-ETM", "Der Film deines Lebens", "", 2011},
	{"Kick.Ass.2.2013.German.DTS.DL.720p.BluRay.x264-Pate_", "Kick Ass 2", "", 2013},
	{"The.Good.German.2006.GERMAN.720p.HDTV.x264-RLsGrp", "The Good German", "", 2006},
}

var ParserShouldParseMovieAlternativeTitles = [][]any{
	{"L'hypothèse.du.movie.volé.AKA.The.Hypothesis.of.the.Movie.Title.1978.1080p.CINET.WEB-DL.AAC2.0.x264-Cinefeel.mkv", []string{"L'hypothèse du movie volé AKA The Hypothesis of the Movie Title", "L'hypothèse du movie volé", "The Hypothesis of the Movie Title"}},
	{"Skjegg.AKA.Rox.Beard.1965.CD1.CRiTERiON.DVDRip.XviD-KG.avi", []string{"Skjegg AKA Rox Beard", "Skjegg", "Rox Beard"}},
	{"Kjeller.chitai.AKA.Basement.of.Shame.1956.1080p.BluRay.x264.FLAC.1.0.mkv", []string{"Kjeller chitai AKA Basement of Shame", "Kjeller chitai", "Basement of Shame"}},
	{"Radarr.Under.Water.(aka.Beneath.the.Code.Freeze).1997.DVDRip.x264.CG-Grzechsin.mkv", []string{"Radarr Under Water (aka Beneath the Code Freeze)", "Radarr Under Water", "Beneath the Code Freeze"}},
	{"Radarr.prodavet. AKA.Radarr.Shift.2005.DVDRip.x264-HANDJOB.mkv", []string{"Radarr prodavet  AKA Radarr Shift", "Radarr prodavet", "Radarr Shift"}},
	{"AKA.2002.DVDRip.x264-HANDJOB.mkv", []string{"AKA"}},
	{"KillRoyWasHere.2000.BluRay.1080p.DTS.x264.dxva-EuReKA.mkv", []string{"KillRoyWasHere"}},
	{"Aka Rox (2008).avi", []string{"Aka Rox"}},
	{"Return Earth to Normal 'em High aka World 2 (2022) 1080p.mp4", []string{"Return Earth to Normal 'em High aka World 2", "Return Earth to Normal 'em High", "World 2"}},
	{"Енола Голмс / Enola Holmes (2020) UHD WEB-DL 2160p 4K HDR H.265 Ukr/Eng | Sub Ukr/Eng", []string{"Енола Голмс / Enola Holmes", "Енола Голмс", "Enola Holmes"}},
	{"Mon cousin a.k.a. My Cousin 2020 1080p Blu-ray DD 5.1 x264.mkv", []string{"Mon cousin AKA My Cousin", "Mon cousin", "My Cousin"}},
	{"Sydney A.K.A. Hard Eight 1996 1080p AMZN WEB-DL DD+ 2.0 H.264.mkv", []string{"Sydney AKA Hard Eight", "Sydney", "Hard Eight"}},
}

var ParserShouldParseMovieFolderName = [][]any{
	{"(1995) Movie Name", "Movie Name"},
}

var ParserShouldParseMovieYear = [][]any{
	{"1776.1979.EXTENDED.720p.BluRay.X264-AMIABLE", 1979},
	{"Movie Name FRENCH BluRay 720p 2016 kjhlj", 2016},
	{"Der.Movie.German.Bluray.FuckYou.Pso.Why.cant.you.follow.scene.rules.1998", 1998},
	{"Movie Name (1897) [DVD].mp4", 1897},
	{"Fear Street 1994 (2021) 1080p WEBRip 5.1 x264 -YTS", 2021},
	{"World Movie Z Movie [2023]", 2023},
	{"Movie Title 1984 2020 IMAX 1080p UHD BluRay DD+7.1 DoVi x265-GROUP", 2020},
	{"Movie Title 1984 (2020) 1080p 3D Blu-ray Remux Atmos 7.1 AVC-GROUP", 2020},
}

var ParserShouldParseTmdbId = [][]any{
	{"Movie Name (2016) {tmdbid-43074}", 43074},
	{"Movie Name (2016) [tmdb-43074]", 43074},
	{"Movie Name (2016) {tmdb-43074}", 43074},
	{"Movie Name (2016) {tmdb-2020}", 2020},
}

var ParserShouldNotParseWrongLanguageInTitle = [][]any{
	{"The.Italian.Movie.2025.720p.BluRay.X264-AMIABLE"},
	{"The.French.Movie.2013.720p.BluRay.x264 - ROUGH[PublicHD]"},
	{"The.German.Doctor.2013.LIMITED.DVDRip.x264-RedBlade"},
	{"The.Good.German.2006.720p.HDTV.x264-TVP"},
	{"German.Lancers.2019.720p.BluRay.x264-UNiVERSUM"},
	{"The.German.2019.720p.BluRay.x264-UNiVERSUM"},
	{"Movie Name (2016) BluRay 1080p DTS-ES AC3 x264-3Li"},
}

var ParserShouldParseHardcodedSubs = [][]any{
	{"Movie.Title.2016.1080p.KORSUB.WEBRip.x264.AAC2.0-RADARR", "KORSUB"},
	{"Movie.Title.2016.1080p.KORSUBS.WEBRip.x264.AAC2.0-RADARR", "KORSUBS"},
	{"Movie Title 2017 HC 720p HDRiP DD5 1 x264-LEGi0N", "Generic Hardcoded Subs"},
	{"Movie.Title.2017.720p.SUBBED.HDRip.V2.XViD-26k.avi", "Generic Hardcoded Subs"},
	{"Movie.Title.2000.1080p.BlueRay.x264.DTS.RoSubbed-playHD", nil},
	{"Movie Title! 2018 [Web][MKV][h264][480p][AAC 2.0][Softsubs]", nil},
	{"Movie Title! 2019 [HorribleSubs][Web][MKV][h264][848x480][AAC 2.0][Softsubs(HorribleSubs)]", nil},
	{"Movie Title! 2024 [Web][x265][1080p][EAC3][MultiSubs]", nil},
}

var ParserShouldParseImdbInTitle = [][]any{
	{"That Italian Movie 2008 [tt1234567] 720p BluRay X264", "tt1234567"},
	{"That Italian Movie 2008 [tt12345678] 720p BluRay X264", "tt12345678"},
}

var ParserShouldNormalizeImdbid = [][]any{
	{"asfd", nil},
	{"123", "tt0000123"},
	{"1234567", "tt1234567"},
	{"tt1234567", "tt1234567"},
	{"tt12345678", "tt12345678"},
	{"12345678", "tt12345678"},
}

var CrapParserShouldNotParseCrap = [][]any{
	{"76El6LcgLzqb426WoVFg1vVVVGx4uCYopQkfjmLe"},
	{"Vrq6e1Aba3U amCjuEgV5R2QvdsLEGYF3YQAQkw8"},
	{"TDAsqTea7k4o6iofVx3MQGuDK116FSjPobMuh8oB"},
	{"yp4nFodAAzoeoRc467HRh1mzuT17qeekmuJ3zFnL"},
	{"oxXo8S2272KE1 lfppvxo3iwEJBrBmhlQVK1gqGc"},
	{"dPBAtu681Ycy3A4NpJDH6kNVQooLxqtnsW1Umfiv"},
	{"password - \"bdc435cb-93c4-4902-97ea-ca00568c3887.337\" yEnc"},
	{"185d86a343e39f3341e35c4dad3f9959"},
	{"ba27283b17c00d01193eacc02a8ba98eeb523a76"},
	{"45a55debe3856da318cc35882ad07e43cd32fd15"},
	{"86420f8ee425340d8894bf3bc636b66404b95f18"},
	{"ce39afb7da6cf7c04eba3090f0a309f609883862"},
	{"THIS SHOULD NEVER PARSE"},
	{"Vh1FvU3bJXw6zs8EEUX4bMo5vbbMdHghxHirc.mkv"},
	{"0e895c37245186812cb08aab1529cf8ee389dd05.mkv"},
	{"08bbc153931ce3ca5fcafe1b92d3297285feb061.mkv"},
	{"185d86a343e39f3341e35c4dad3ff159"},
	{"ah63jka93jf0jh26ahjas961.mkv"},
	{"qrdSD3rYzWb7cPdVIGSn4E7"},
	{"QZC4HDl7ncmzyUj9amucWe1ddKU1oFMZDd8r0dEDUsTd"},
	{"abc.xyz.af6021c37f7852"},
}

var CrapParserShouldNotParseRandom = [][]any{
	{32},
	{40},
}

var CrapParserShouldNotParseFileNameWithoutProperSpacing = [][]any{
	{"thebiggestmovie1618finale"},
}

var CrapParserShouldNotParseInvalidReleaseName = [][]any{
	{"Big Movie (S01E18) Complete 360p HDTV AAC H.264-NEXT"},
}

var EditionParserShouldParseEdition = [][]any{
	{"Movie Title 2012 Directors Cut", "Directors Cut"},
	{"Movie Title 1999 (Despecialized).mkv", "Despecialized"},
	{"Movie Title.2012.(Special.Edition.Remastered).[Bluray-1080p].mkv", "Special Edition Remastered"},
	{"Movie Title 2012 Extended", "Extended"},
	{"Movie Title 2012 Extended Directors Cut Fan Edit", "Extended Directors Cut Fan Edit"},
	{"Movie Title 2012 Director's Cut", "Director's Cut"},
	{"Movie Title 2012 Directors Cut", "Directors Cut"},
	{"Movie Title.2012.(Extended.Theatrical.Version.IMAX).BluRay.1080p.2012.asdf", "Extended Theatrical Version IMAX"},
	{"2021 A Movie (1968) Director's Cut .mkv", "Director's Cut"},
	{"2021 A Movie 1968 (Extended Directors Cut FanEdit)", "Extended Directors Cut FanEdit"},
	{"A Fake Movie 2035 2012 Directors.mkv", "Directors"},
	{"Movie 2049 Director's Cut.mkv", "Director's Cut"},
	{"Movie Title 2012 50th Anniversary Edition.mkv", "50th Anniversary Edition"},
	{"Movie 2012 2in1.mkv", "2in1"},
	{"Movie 2012 IMAX.mkv", "IMAX"},
	{"Movie 2012 Restored.mkv", "Restored"},
	{"Movie Title.Special.Edition.Fan Edit.2012..BRRip.x264.AAC-m2g", "Special Edition Fan Edit"},
	{"Movie Title (Despecialized) 1999.mkv", "Despecialized"},
	{"Movie Title.(Special.Edition.Remastered).2012.[Bluray-1080p].mkv", "Special Edition Remastered"},
	{"Movie Title Extended 2012", "Extended"},
	{"Movie Title Extended Directors Cut Fan Edit 2012", "Extended Directors Cut Fan Edit"},
	{"Movie Title Director's Cut 2012", "Director's Cut"},
	{"Movie Title Directors Cut 2012", "Directors Cut"},
	{"Movie Title.(Extended.Theatrical.Version.IMAX).2012.BluRay.1080p.asdf", "Extended Theatrical Version IMAX"},
	{"Movie Director's Cut (1968).mkv", "Director's Cut"},
	{"2021 A Movie (Extended Directors Cut FanEdit) 1968 Bluray 1080p", "Extended Directors Cut FanEdit"},
	{"A Fake Movie 2035 Directors 2012.mkv", "Directors"},
	{"Movie Director's Cut 2049.mkv", "Director's Cut"},
	{"Movie Title 50th Anniversary Edition 2012.mkv", "50th Anniversary Edition"},
	{"Movie 2in1 2012.mkv", "2in1"},
	{"Movie IMAX 2012.mkv", "IMAX"},
	{"Fake Movie Final Cut 2016", "Final Cut"},
	{"Fake Movie 2016 Final Cut ", "Final Cut"},
	{"My Movie GERMAN Extended Cut 2016", "Extended Cut"},
	{"My.Movie.GERMAN.Extended.Cut.2016", "Extended Cut"},
	{"My.Movie.GERMAN.Extended.Cut", "Extended Cut"},
	{"My.Movie.Assembly.Cut.1992.REPACK.1080p.BluRay.DD5.1.x264-Group", "Assembly Cut"},
	{"Movie.1987.Ultimate.Hunter.Edition.DTS-HD.DTS.MULTISUBS.1080p.BluRay.x264.HQ-TUSAHD", "Ultimate Hunter Edition"},
	{"Movie.1950.Diamond.Edition.1080p.BluRay.x264-nikt0", "Diamond Edition"},
	{"Movie.Title.1990.Ultimate.Rekall.Edition.NORDiC.REMUX.1080p.BluRay.AVC.DTS-HD.MA5.1-TWA", "Ultimate Rekall Edition"},
	{"Movie.Title.1971.Signature.Edition.1080p.BluRay.FLAC.2.0.x264-TDD", "Signature Edition"},
	{"Movie.1979.The.Imperial.Edition.BluRay.720p.DTS.x264-CtrlHD", "Imperial Edition"},
	{"Movie.1997.Open.Matte.1080p.BluRay.x264.DTS-FGT", "Open Matte"},
}

var EditionParserShouldNotParseEdition = [][]any{
	{"Movie.Holiday.Special.1978.DVD.REMUX.DD.2.0-ViETNAM"},
	{"Directors.Cut.German.2006.COMPLETE.PAL.DVDR-LoD"},
	{"Movie Impossible: Rogue Movie 2012 Bluray"},
	{"Loving.Movie.2018.TS.FRENCH.MD.x264-DROGUERiE"},
	{"Uncut.Movie.2019.720p.BluRay.x264-YOL0W"},
	{"The.Christmas.Edition.1941.720p.HDTV.x264-CRiMSON"},
}

var NormalizeTitleShouldNormalizeSeriesTitle = [][]any{
	{"Conan", "conan"},
	{"Castle (2009)", "castle2009"},
	{"Parenthood.2010", "parenthood2010"},
	{"Law_and_Order_SVU", "lawordersvu"},
}

var NormalizeTitleShouldRemoveSpecialCharactersAndCasing = [][]any{
	{"CaPitAl", "capital"},
	{"peri.od", "period"},
	{"this.^&%^**$%@#$!That", "thisthat"},
	{"test/test", "testtest"},
	{"90210", "90210"},
	{"24", "24"},
	{"I'm a cyborg, but that's OK", "imcyborgbutthatsok"},
	{"Im a cyborg, but thats ok", "imcyborgbutthatsok"},
	{"Test: Something à Deux", "testsomethingdeux"},
	{"Parler à", "parlera"},
}

var NormalizeTitleShouldRemoveCommonWordsFromMiddleOfTitle = [][]any{
	{"the"},
	{"and"},
	{"or"},
	{"an"},
	{"of"},
}

var NormalizeTitleShouldNotRemoveCommonWordsFromEndOfTitle = [][]any{
	{"the"},
	{"and"},
	{"or"},
	{"an"},
	{"of"},
}

var NormalizeTitleShouldNotRemoveCommonWordsInTheMiddleOfWord = [][]any{
	{"the"},
	{"and"},
	{"or"},
	{"a"},
	{"an"},
	{"of"},
}

var NormalizeTitleShouldNotRemoveFromTheBeginningOfTheTitle = [][]any{
	{"The Office", "theoffice"},
	{"The Tonight Show With Jay Leno", "thetonightshowwithjayleno"},
	{"The.Daily.Show", "thedailyshow"},
}

var NormalizeTitleShouldNotCleanWordFromBeginningOfString = [][]any{
	{"the"},
	{"and"},
	{"or"},
	{"a"},
	{"an"},
	{"of"},
}

var SlugParserShouldReplaceAccents = [][]any{
	{"tèst", "test"},
	{"têst", "test"},
	{"tëst", "test"},
	{"tËst", "test"},
	{"áccent", "accent"},
	{"àccent", "accent"},
	{"âccent", "accent"},
	{"Äccent", "accent"},
	{"åccent", "accent"},
	{"acceñt", "accent"},
	{"ßtest", "test"},
	{"œtest", "test"},
	{"Œtest", "test"},
	{"Øtest", "test"},
}

var SlugParserShouldReplaceSpecialCharacters = [][]any{
	{"Test'Result"},
	{"Test$Result"},
	{"Test(Result"},
	{"Test)Result"},
	{"Test*Result"},
	{"Test?Result"},
	{"Test/Result"},
	{"Test=Result"},
	{"Test\\Result"},
}

var SlugParserShouldLowercaseCapitals = [][]any{
	{"ThIS IS A MiXeD CaSe SensItIvE ValUe"},
}

var SlugParserShouldTrimTrailingDashesAndUnderscores = [][]any{
	{"test----"},
	{"test____"},
	{"test-_--_"},
}

var SlugParserShouldReplaceSpacesWithDash = [][]any{
	{"test result"},
	{"test     result"},
}

var SlugParserShouldReplaceDoubleOccurence = [][]any{
	{"test     result", "test-result"},
	{"test-----result", "test-result"},
	{"test_____result", "test_result"},
}

var SlugParserShouldReplaceSpecialCharactersWithDashWhenEnabled = [][]any{
	{"Test'Result"},
	{"Test$Result"},
	{"Test(Result"},
	{"Test)Result"},
	{"Test*Result"},
	{"Test?Result"},
	{"Test/Result"},
	{"Test=Result"},
	{"Test\\Result"},
}

var SlugParserShouldNotReplaceSpecialCharactersWithDashWhenDisabled = [][]any{
	{"Test'Result"},
	{"Test$Result"},
	{"Test(Result"},
	{"Test)Result"},
	{"Test*Result"},
	{"Test?Result"},
	{"Test/Result"},
	{"Test=Result"},
	{"Test\\Result"},
}

var SlugParserShouldTrimTrailingDashesAndUnderscoresBasedOnList = [][]any{
	{"test----", "-_", "test"},
	{"test____", "-_", "test"},
	{"test-_-_", "-_", "test"},
	{"test----", "-", "test"},
	{"test____", "-", "test____"},
	{"test-_-_", "-", "test-_-_"},
	{"test----", "_", "test----"},
	{"test____", "_", "test"},
	{"test-_-_", "_", "test-_-"},
	{"test----", "", "test----"},
	{"test____", "", "test____"},
	{"test-_-_", "", "test-_-_"},
}

var SlugParserShouldReplaceDuplicateCharactersBasedOnList = [][]any{
	{"test----result", "-_", "test-result"},
	{"test____result", "-_", "test_result"},
	{"test_-_-result", "-_", "test-result"},
	{"test-_-_result", "-_", "test_result"},
	{"test----result", "-", "test-result"},
	{"test____result", "-", "test____result"},
	{"test-_-_result", "-", "test-_-_result"},
	{"test----result", "_", "test----result"},
	{"test____result", "_", "test_result"},
	{"test-_-_result", "_", "test-_-_result"},
	{"test----result", "", "test----result"},
	{"test____result", "", "test____result"},
	{"test-_-_result", "", "test-_-_result"},
}

var UrlShouldNotParseUrlInName = [][]any{
	{"[www.test.com] - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"test.net - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"[www.test-hyphen.com] - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"www.test123.org - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"[test.co.uk] - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"www.test-hyphen.net.au - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"[www.test123.co.nz] - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"test-hyphen123.org.au - Movie.Title.2023.720p.HDTV.X264-DIMENSION", "Movie Title"},
	{"[www.test123.de] - Mad Movie Title 2023 [Bluray720p]", "Mad Movie Title"},
	{"www.test-hyphen.de - Mad Movie Title 2023 [Bluray1080p]", "Mad Movie Title"},
	{"www.test123.co.za - The Movie Title Bros. (2023)", "The Movie Title Bros."},
	{"[www.test-hyphen.ca] - Movie Title (2023)", "Movie Title"},
	{"test123.ca - Movie Time 2023 720p HDTV x264 CRON", "Movie Time"},
	{"[www.test-hyphen123.co.za] - Movie Title 2023", "Movie Title"},
	{"(movieawake.com) Movie Title 2023 [720p] [English Subbed]", "Movie Title"},
}

var UrlShouldNotParseUrlInGroup = [][]any{
	{"Movie.2023.English.HDTV.XviD-LOL[www.abb.com]", "LOL"},
	{"Movie Title 2023 English HDTV XviD LOL[www.academy.org]", nil},
	{"Movie Title Now 2023 DVDRip XviD RUNNER[www.aetna.net]", nil},
	{"Movie.Title.2023.DVDRip.XviD-RUNNER[www.alfaromeo.io]", "RUNNER"},
	{"Movie.Title.2023.English.HDTV.XviD-LOL[www.abbott.gov]", "LOL"},
	{"Movie Title 2023 English HDTV XviD LOL[www.actor.org]", nil},
	{"Movie Title Future 2023 DVDRip XviD RUNNER[www.allstate.net]", nil},
}
