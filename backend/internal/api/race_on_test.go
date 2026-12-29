//go:build race

package api

// raceSlowdown scales TestTablesTransferBigMoveIsBounded's time limit: 44.2 s measured under the race detector (limit 10 s without it).
const raceSlowdown = 7

// raceMemory scales TestImportTablesV3ExportOfAngleBracketsBounded/yaml's memory limit: 210 MB measured under the race detector (limit 200 MB without it).
const raceMemory = 2
