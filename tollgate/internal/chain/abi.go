package chain

import (
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// BurnedTopic is keccak256("Burned(bytes32,address,uint256,uint256)").
var BurnedTopic = common.HexToHash("0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a")

const abiJSON = `[
  {"type":"function","name":"account","stateMutability":"nonpayable","inputs":[
    {"name":"paymentId","type":"bytes32"},
    {"name":"payer","type":"address"},
    {"name":"usdcAmount","type":"uint256"},
    {"name":"fee","type":"uint256"},
    {"name":"rebate","type":"uint256"}
  ],"outputs":[]},
  {"type":"function","name":"mint","stateMutability":"nonpayable","inputs":[
    {"name":"paymentId","type":"bytes32"},
    {"name":"payer","type":"address"},
    {"name":"rebateUsdc","type":"uint256"}
  ],"outputs":[]},
  {"type":"function","name":"quote","stateMutability":"view","inputs":[
    {"name":"usdcValue","type":"uint256"}
  ],"outputs":[{"name":"points","type":"uint256"}]},
  {"type":"function","name":"harvest","stateMutability":"nonpayable","inputs":[
    {"name":"payer","type":"address"}
  ],"outputs":[]},
  {"type":"function","name":"setCustomer","stateMutability":"nonpayable","inputs":[
    {"name":"who","type":"address"},
    {"name":"allowed","type":"bool"}
  ],"outputs":[]},
  {"type":"function","name":"seed","stateMutability":"nonpayable","inputs":[
    {"name":"usdcAmount","type":"uint256"}
  ],"outputs":[]},
  {"type":"function","name":"setPoolOpen","stateMutability":"nonpayable","inputs":[
    {"name":"open","type":"bool"}
  ],"outputs":[]},
  {"type":"function","name":"poolOpen","stateMutability":"view","inputs":[],"outputs":[
    {"name":"","type":"bool"}
  ]},
  {"type":"function","name":"expirySeconds","stateMutability":"view","inputs":[],"outputs":[
    {"name":"","type":"uint64"}
  ]},
  {"type":"event","name":"Burned","inputs":[
    {"name":"paymentId","type":"bytes32","indexed":true},
    {"name":"payer","type":"address","indexed":true},
    {"name":"points","type":"uint256","indexed":false},
    {"name":"usdcLiability","type":"uint256","indexed":false}
  ]}
]`

var parsedABI abi.ABI

func init() {
	var err error
	parsedABI, err = abi.JSON(strings.NewReader(abiJSON))
	if err != nil {
		panic(err)
	}
}
