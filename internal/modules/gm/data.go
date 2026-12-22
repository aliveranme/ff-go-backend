// Code generated from the official client tables (zhaoTemplates.lua, zhaoColors.lua,
// skillAfterAffix.lua, zhaosText.lua, zhaosTrait.lua, breakthrough, fistFoot). DO NOT EDIT.

package gm

var breakthroughItems = []string{
	"skillUpItem01", "skillUpItem02", "skillUpItem03", "skillUpItem04", "skillUpItem05", "skillUpItem06",
	"skillUpItem07", "skillUpItem08", "skillUpItem09", "skillUpItem10", "skillUpItem11", "skillUpItem12",
	"skillUpItem13", "skillUpItem14", "skillUpItem15", "skillUpItem16", "skillUpItem17", "skillUpItem18",
	"skillUpItem19", "skillUpItem20", "skillUpItem21", "skillUpItem22", "skillUpItem23", "skillUpItem24",
}

var martialCurrencies = []string{
	"amartial", "bmartial", "cmartial", "dmartial",
}

var forgeMaterialIDs = []string{
	"duanzaocailiao1", "duanzaocailiao2", "duanzaocailiao3", "duanzaocailiao4", "duanzaocailiao5", "duanzaocailiao6",
	"duanzaocailiao7", "duanzaocailiao8", "duanzaocailiao9", "duanzaocailiao10", "duanzaocailiao11",
	"duanzaocailiao12", "duanzaocailiao13", "duanzaocailiao14", "duanzaocailiao15", "duanzaocailiao16",
	"duanzaocailiao17", "duanzaocailiao18", "duanzaocailiao19", "duanzaocailiao20", "duanzaocailiao21",
	"duanzaocailiao22",
}

var refineMaterialIDs = []string{
	"cuiliancailiao1", "cuiliancailiao2", "cuiliancailiao3", "cuiliancailiao4", "cuiliancailiao5", "cuiliancailiao6",
	"cuiliancailiao7", "cuiliancailiao8", "cuiliancailiao9", "cuiliancailiao10", "cuiliancailiao11",
	"cuiliancailiao12", "cuiliancailiao13", "cuiliancailiao14", "cuiliancailiao15", "cuiliancailiao16",
	"cuiliancailiao17", "cuiliancailiao18", "cuiliancailiao19", "cuiliancailiao20", "cuiliancailiao21",
	"cuiliancailiao22",
}

var fistBranchTypes = []string{
	"10010", "10020", "10030", "10040", "10050",
}

const (
	fistBranchMaxExp      = int64(133171)
	fistTechniqueMaxLevel = int64(10)
	fistTalentPageMax     = int64(12)
	fistPointMax          = int64(1000000)
)

var fistTechniqueIDs = []string{
	"10001", "10002", "10003", "10004", "10005", "10006", "10007", "10008", "10009", "10010", "20001", "20002", "20003",
	"20004", "20005", "20006", "20007", "20008", "20009", "20010", "30001", "30002", "30003", "30004", "30005", "30006",
	"30007", "30008", "30009", "30010", "40001", "40002", "40003", "40004", "40005", "40006", "40007", "40008", "40009",
	"40010", "50001", "50002", "50003", "50004", "50005", "50006", "50007", "50008", "50009", "50010",
}

var selfSkillColors = []string{
	"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12",
}

var selfSkillAffixs = []string{
	"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "10001", "10002", "10003", "10004", "10005",
	"10006", "10007", "10008", "20001", "20002", "20003", "20004", "20005", "20006", "20007", "20008", "20009", "30001",
	"30002", "30003", "30004", "30005", "30006", "30007", "40001", "40002", "40003", "40004", "40005", "40006", "50001",
	"50002", "50003", "50004", "50005", "50006", "50007", "50008", "50009", "60001", "60002", "60003", "60004", "60005",
	"60006", "60007", "60008", "70001", "70002", "70003", "70004", "70005", "70006", "70007", "70008", "80001", "80002",
	"80003", "80004", "80005", "80006", "80007", "80008", "80009", "80010", "90001", "90002", "90003", "90004", "90005",
	"90006", "100001", "100002", "100003", "100004", "100005", "100006", "100007", "100008", "100009", "110001", "110002",
	"110003", "110004", "110005", "110006", "110007", "110008", "120001", "120002", "120003", "120004", "120005", "120006",
	"120007", "120008", "120009", "130001", "130002", "130003", "130004", "130005", "140001", "140002", "140003", "140004",
	"140005", "140006", "140007", "150001", "150002",
}

var selfSkillDscSeries = []string{
	"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "20", "21", "22", "23",
	"24", "25", "26", "27", "28", "29", "30", "31", "32", "33", "34", "35", "36", "37", "38", "39", "40", "41", "42", "43", "44",
	"45", "46", "47", "48", "49", "50", "51", "52", "53", "54", "55", "56", "57", "58", "59", "60", "61", "62", "63", "64", "65",
	"66", "67", "68", "69", "70", "71", "72", "73", "74", "75", "76", "77", "78", "79", "80", "81", "82", "83", "84",
}

var selfSkillZhaoTemplates = map[string][]int64{
	"1001": {10010, 1010100, 10030, 10040},
	"1002": {20010, 1010200, 20020, 20030},
	"1003": {30010, 1010300, 30030, 30040},
	"1004": {40010, 1010400, 40040, 40060},
	"1005": {50010, 1010500, 50030, 50040},
	"2001": {60010, 1010600, 60020, 60030},
	"2002": {70010, 1010700, 70030, 70040},
	"2003": {80010, 1010800, 80030, 80040},
	"2004": {90010, 1010900, 90040, 90060},
	"2005": {100010, 1011000, 100030, 100050},
	"2006": {110010, 1011100, 110070, 110130},
	"2007": {120010, 1011200, 120050, 120080},
	"3001": {130010, 130020, 130030, 130040},
	"4001": {140010, 140020, 140030, 140040},
	"5001": {150010, 150020, 150030, 150040},
}

var selfSkillAtkTraitIDs = []string{
	"atkD01", "atkD02", "atkD03", "atkD04", "atkD05", "atkPD01", "atkPD02", "atkPD03", "atkPD04", "atkPD05", "atkPU01",
	"atkPU02", "atkPU03", "atkPU04", "atkPU05", "atkQPD01", "atkQPD02", "atkQPD03", "atkQPD04", "atkQPD05", "atkQPU01",
	"atkQPU02", "atkQPU03", "atkQPU04", "atkQPU05", "atkU01", "atkU02", "atkU03", "atkU04", "atkU05", "atkU06", "atkU07",
	"atkU08", "atkU09", "atkU10", "atkUB01", "atkUB02", "atkUB03", "atkUB04", "atkUB05", "atkUhitD01", "atkUhitD02",
	"atkUhitD03", "atkUhitD04", "atkUhitD05", "atkUhitD06", "atkUhitD07", "atkUhitD08", "atkUhitD09", "atkUhitD10",
	"atkUhitD11",
}

var selfSkillDefTraitIDs = []string{}
