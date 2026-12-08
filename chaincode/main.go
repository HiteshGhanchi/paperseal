package main

import (
	"log"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
	"github.com/paperseal/chaincode/contract"
)

func main() {
	cc, err := contractapi.NewChaincode(&contract.PaperSealContract{})
	if err != nil {
		log.Panicf("create paperseal chaincode: %v", err)
	}
	cc.Info.Title = "PaperSeal"
	cc.Info.Version = "1.0.0"
	if err := cc.Start(); err != nil {
		log.Panicf("start paperseal chaincode: %v", err)
	}
}
