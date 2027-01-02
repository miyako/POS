# ReceiptPrinter, CashDrawer, Receipt

```4d
var $target; $uri : Text
$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$uri:="tcp://192.168.1.50:9100?driver=escpos&encoding=cp858&openLevel=high"

var $receipt : cs.POSDevices.Receipt
$receipt:=cs.POSDevices.Receipt.new()
$receipt.line("MY SHOP"; New object("align"; "center"; "double"; True))
$receipt.row("Coffee"; "4.50").row("TOTAL"; "4.50"; New object("bold"; True))
$receipt.qr("https://example.com/r/1001").feed(2).cut("partial").openDrawer()

var $printer : cs.POSDevices.ReceiptPrinter
$printer:=cs.POSDevices.ReceiptPrinter.new($target; $uri)
$result:=$printer.printReceipt($receipt)

Case of
	: ($result.ok)
		// $result.delivery: "processed" (device answered) or "sent"
	: ($result.delivery="not_sent")
		// safe to retry
	Else
		// "unknown": ask the cashier to look before printing again
End case

var $drawer : cs.POSDevices.CashDrawer
$drawer:=cs.POSDevices.CashDrawer.new($target; "serial://COM4?driver=apg")
$result:=$drawer.open()
```

Calls block for up to `timeoutMs` (default 15 s): run them in a worker, not the UI process.

## CLI version protocol

```4d
// posdev --version
// {"protocol":1,"version":"21.0.5"}
```
