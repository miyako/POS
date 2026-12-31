Class extends _Device

Class constructor($target : Text; $device : Text)
	Super($target; $device)

Function printReceipt($receipt : cs.Receipt)->$result : Object
	$result:=This._withJob("print"; $receipt; New collection)

// Writes the exact device payload to a new file; nothing is sent.
Function preview($receipt : cs.Receipt; $out : 4D.File)->$result : Object
	$result:=This._withJob("render"; $receipt; New collection("--out"; $out))

Function status()->$result : Object
	$result:=This._invoke("status"; New collection)

// Serial port names on this machine. The device URI is not used.
Function ports()->$result : Object
	$result:=This._decode(This._cli.execute(New collection("ports")))

Function _withJob($command : Text; $receipt : cs.Receipt; $extra : Collection)->$result : Object
	var $job : 4D.File
	If ($receipt=Null)
		return New object("ok"; False; "delivery"; "not_sent"; "error"; New object("code"; "invalid_argument"; "message"; "Receipt is required"))
	End if
	$job:=Folder(Temporary folder; fk platform path).file("posdev-"+Generate UUID+".json")
	$job.setText(JSON Stringify($receipt.toObject()))
	$extra.unshift("--job"; $job)
	$result:=This._invoke($command; $extra)
	$job.delete()
