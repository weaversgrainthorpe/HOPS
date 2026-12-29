//go:build !race

package api

// raceSlowdown scales TestTablesTransferBigMoveIsBounded's time limit (1 without the race detector).
const raceSlowdown = 1

// raceMemory scales TestImportTablesV3ExportOfAngleBracketsBounded/yaml's memory limit (1 without the race detector).
const raceMemory = 1
