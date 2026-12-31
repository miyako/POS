// Shared binding between a device URI and the bundled posdev CLI.
property _cli : cs._CLI
property device : Text
property timeoutMs : Integer

Class constructor($target : Text; $device : Text)
	This._cli:=cs._CLI.new("posdev"; $target)
	This.device:=$device
	This.timeoutMs:=15000  // CLI accepts up to 25000, below _Process's 30 s

Function capabilities()->$result : Object
	$result:=This._invoke("capabilities"; New collection)

Function _invoke($command : Text; $extra : Collection)->$result : Object
	var $arguments : Collection
	$arguments:=New collection($command)
	If (This.device#"")
		$arguments.push("--device"; This.device; "--timeout-ms"; String(This.timeoutMs))
	End if
	$result:=This._decode(This._cli.execute($arguments.combine($extra)))

// Adds .value and .delivery: "not_sent" | "sent" | "processed" | "unknown".
Function _decode($result : Object)->$decoded : Object
	var $text; $previous : Text
	var $payload : Variant
	var CLI_LastErrors : Collection
	$decoded:=$result
	If ($result.ok)
		$text:=$result.stdout
	Else
		Case of
			: ($result.error.code="cli_error")
				$decoded.delivery:="unknown"
				$text:=$result.stderr
			: (($result.error.code="process_terminated") | ($result.error.code="process_error"))
				$decoded.delivery:="unknown"  // killed mid-job: it may have printed
				return $decoded
			Else
				$decoded.delivery:="not_sent"  // never launched
				return $decoded
		End case
	End if
	$previous:=Method called on error(ek local)
	ON ERR CALL("_CaptureError"; ek local)
	$payload:=JSON Parse($text)
	ON ERR CALL($previous; ek local)
	CLI_LastErrors:=Null
	If (Value type($payload)#Is object)
		$decoded.ok:=False
		$decoded.delivery:="unknown"
		$decoded.error:=New object("code"; "invalid_protocol"; "message"; "CLI response must be a JSON object")
		return $decoded
	End if
	If (Value type($payload.protocol)#Is real)
		$decoded.ok:=False
		$decoded.delivery:="unknown"
		$decoded.error:=New object("code"; "invalid_protocol"; "message"; "Unsupported CLI protocol version")
		return $decoded
	End if
	If ($payload.protocol#1)
		$decoded.ok:=False
		$decoded.delivery:="unknown"
		$decoded.error:=New object("code"; "invalid_protocol"; "message"; "Unsupported CLI protocol version")
		return $decoded
	End if
	If ($decoded.ok)
		$decoded.value:=$payload
		$decoded.delivery:=$payload.delivery
	Else
		$decoded.error:=$payload.error
		$decoded.delivery:=$payload.error.delivery
	End if
