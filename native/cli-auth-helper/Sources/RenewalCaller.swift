import Foundation
import Security

// An untrusted shell may invoke this helper directly. Check the live caller
// on every renewal operation, including requests inside a helper session.
func verifyRenewalCaller() throws {
    let pid = getppid()
    let attributes = [kSecGuestAttributePid as String: NSNumber(value: pid)]
    let rule = "anchor apple generic and identifier \"io.riido.cli\" and certificate leaf[subject.OU] = \"\(SigningPolicy.team)\" and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
    var requirement: SecRequirement?
    var code: SecCode?
    var parent: SecStaticCode?
    var details: CFDictionary?
    guard pid > 1,
          SecRequirementCreateWithString(rule as CFString, [], &requirement) == errSecSuccess, let requirement,
          SecCodeCopyGuestWithAttributes(nil, attributes as CFDictionary, [], &code) == errSecSuccess, let code,
          SecCodeCheckValidity(code, SecCSFlags(rawValue: kSecCSStrictValidate), requirement) == errSecSuccess,
          SecCodeCopyStaticCode(code, [], &parent) == errSecSuccess, let parent,
          SecCodeCopySigningInformation(parent, SecCSFlags(rawValue: kSecCSSigningInformation), &details) == errSecSuccess,
          let info = details as? [String: Any],
          let flags = info[kSecCodeInfoFlags as String] as? NSNumber,
          flags.uint32Value & SecCodeSignatureFlags.runtime.rawValue != 0,
          flags.uint32Value & SecCodeSignatureFlags.adhoc.rawValue == 0,
          (info[kSecCodeInfoEntitlementsDict as String] as? [String: Any] ?? [:]).isEmpty,
          getppid() == pid
    else { throw HelperFailure.unavailable }
}
