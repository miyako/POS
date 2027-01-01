//%attributes = {"invisible":true}
var $ignored : Integer
var $parameter; $name; $target : Text
var $folderPath; $drawerURI : Text
var $request; $result; $report : Object
var $tool : cs.POSDevices.ReceiptPrinter
var $drawer : cs.POSDevices.CashDrawer
var $receipt : cs.POSDevices.Receipt
var $requestFile; $statusFile : 4D.File
var $renamedExecutable; $jobFile; $outFile; $drawerFile : 4D.File
var $cases : Collection
var $invalid : Variant
var HOST_StatusFile : 4D.File
var HOST_Phase : Text
var HOST_PreviousHandler : Text
$ignored:=Get database parameter(User param value; $parameter)
If (Is Windows)
	$requestFile:=File($parameter; fk platform path)
Else
	$requestFile:=File($parameter; fk posix path)
End if
$request:=JSON Parse($requestFile.getText())
If (Is Windows)
	$statusFile:=File($request.status; fk platform path)
Else
	$statusFile:=File($request.status; fk posix path)
End if
$statusFile.setText("{\"success\":false,\"phase\":\"starting\"}")
HOST_StatusFile:=$statusFile
HOST_Phase:="constructor"
HOST_PreviousHandler:=Method called on error(ek local)
ON ERR CALL("Host_error"; ek local)
$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$tool:=cs.POSDevices.ReceiptPrinter.new($target; "tcp://127.0.0.1:1?driver=escpos")
$receipt:=cs.POSDevices.Receipt.new()
$receipt.line("Hello")
$report:=New object("success"; True; "finished"; False; "cases"; New collection)
$report.compiled:=$tool._cli.compiled
HOST_Phase:="renamed executable"
If (Is Windows)
	$renamedExecutable:=File($request.executable; fk platform path)
Else
	$renamedExecutable:=File($request.executable; fk posix path)
End if
$report.renamedExecutable:=cs.POSDevices._Process.new().execute($renamedExecutable; New collection("--version"))
If (Not($report.renamedExecutable.ok))
	$report.success:=False
End if
HOST_Phase:="feature cases"
If ($request.expectCompiled#$report.compiled)
	$report.success:=False
End if
$result:=$tool.capabilities()
$report.cases.push($result)
If (Not($result.ok)) | ($result.value.driver#"escpos")
	$report.success:=False
End if
$result:=$tool._decode(cs.POSDevices._CLI.new("posdev"; $target).execute(New collection("--version")))
$report.version:=$result
If (Not($result.ok)) | ($result.value.version#"21.0.0")
	$report.success:=False
End if
$outFile:=Folder(Temporary folder; fk platform path).file("posdev-smoke-"+Generate UUID+".bin")
$result:=$tool.preview($receipt; $outFile)
$report.cases.push($result)
If (Not($result.ok)) | ($result.value.bytes#20) | (Not($outFile.exists))
	$report.success:=False
Else
	If ($outFile.size#20)
		$report.success:=False
	End if
End if
$outFile.delete()
$drawerFile:=Folder(Temporary folder; fk platform path).file("posdev-smoke-drawer-"+Generate UUID+".bin")
If (Is Windows)
	$drawerURI:="file:///"+Replace string($drawerFile.path; "\\"; "/")+"?driver=escpos"
Else
	$drawerURI:="file://"+$drawerFile.path+"?driver=escpos"
End if
$drawer:=cs.POSDevices.CashDrawer.new($target; $drawerURI)
$result:=$drawer.open(1; 100)
$report.cases.push($result)
If (Not($result.ok)) | ($result.value.bytes#5) | ($result.value.delivery#"sent")
	$report.success:=False
End if
$drawerFile.delete()
$result:=$tool.printReceipt(Null)
$report.invalid:=$result
If ($result.ok | ($result.error.code#"invalid_argument") | ($result.delivery#"not_sent"))
	$report.success:=False
End if
HOST_Phase:="missing executable"
$result:=cs.POSDevices._CLI.new("missing-cli"; $target).execute(New collection("--version"))
$report.missing:=$result
If ($result.error.code#"missing_executable")
	$report.success:=False
End if
$result:=cs.POSDevices.ReceiptPrinter.new("unsupported-arm-target"; "tcp://127.0.0.1:1?driver=escpos").capabilities()
$report.unsupported:=$result
If ($result.error.code#"unsupported_architecture")
	$report.success:=False
End if
HOST_Phase:="launch failure"
$result:=cs.POSDevices._Process.new().execute($requestFile; New collection)
$report.launch:=$result
If ($result.error.code#"launch_failed")
	$report.success:=False
End if
HOST_Phase:="malformed protocol"
$result:=$tool._decode(New object("ok"; True; "stdout"; "not json"; "stderr"; ""; "exitCode"; 0))
$report.protocol:=$result
If ($result.error.code#"invalid_protocol")
	$report.success:=False
End if
$report.protocolTypes:=New collection
For each ($name; New collection("{\"protocol\":true,\"value\":\"invalid\"}"; "{\"protocol\":false,\"value\":\"invalid\"}"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0))
	$report.protocolTypes.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each
$result:=$tool._decode(New object("ok"; True; "stdout"; "{\"protocol\":null,\"value\":\"invalid\"}"; "stderr"; ""; "exitCode"; 0))
$report.protocolNull:=$result
If ($result.ok | ($result.error.code#"invalid_protocol"))
	$report.success:=False
End if
$report.protocolScalars:=New collection
For each ($name; New collection("true"; "false"; "null"; "1"; "[]"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0))
	$report.protocolScalars.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each
HOST_Phase:="File argument"
$jobFile:=Folder(Temporary folder; fk platform path).file("posdev-smoke-job-"+Generate UUID+".json")
$jobFile.setText(JSON Stringify($receipt.toObject()))
$outFile:=Folder(Temporary folder; fk platform path).file("posdev-smoke-out-"+Generate UUID+".bin")
$result:=cs.POSDevices._CLI.new("posdev"; $target).execute(New collection("render"; "--device"; "tcp://127.0.0.1:1?driver=escpos"; "--job"; $jobFile; "--out"; $outFile))
$report.fileArgument:=$result
If (Not($result.ok))
	$report.success:=False
Else
	If (Not($outFile.exists))
		$report.success:=False
	End if
End if
$report.rejectedArguments:=New collection
HOST_Phase:="scalar arguments"
For each ($invalid; New collection(123; 1.25; True; False; Null; Current date; Current time; New collection; New object))
	$result:=cs.POSDevices._Process.new().execute($requestFile; New collection($invalid))
	$report.rejectedArguments.push(New object("type"; Value type($invalid); "result"; $result))
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each
$report.rejectedNul:=New collection
HOST_Phase:="NUL arguments"
For each ($name; New collection(Char(0)+"prefix"; "middle"+Char(0)+"suffix"; "trailing"+Char(0)))
	$result:=cs.POSDevices._Process.new().execute($requestFile; New collection($name))
	$report.rejectedNul.push($result)
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each
$report.missingFile:=cs.POSDevices._Process.new().execute(Null; New collection)
$report.missingArguments:=cs.POSDevices._Process.new().execute($requestFile; Null)
If ($report.missingFile.ok | ($report.missingFile.error.code#"invalid_argument"))
	$report.success:=False
End if
If ($report.missingArguments.ok | ($report.missingArguments.error.code#"invalid_argument"))
	$report.success:=False
End if
HOST_Phase:="Folder argument"
$result:=cs.POSDevices._CLI.new("posdev"; $target).execute(New collection("render"; "--device"; "tcp://127.0.0.1:1?driver=escpos"; "--job"; $jobFile; "--out"; $requestFile.parent))
$report.folderArgument:=$result
If ($result.ok)
	$report.success:=False
End if
$jobFile.delete()
$outFile.delete()
$report.finished:=True
ON ERR CALL(HOST_PreviousHandler; ek local)
$statusFile.setText(JSON Stringify($report))
HOST_StatusFile:=Null
HOST_Phase:=""
HOST_PreviousHandler:=""
QUIT 4D
