import AppFlow
import AuthenticationServices
import RaceEngine
import SwiftUI

struct SignInView: View {
    let model: AppModel

    /// The raw nonce of the Apple request in flight. Apple gets its SHA-256, the server gets this.
    @State private var nonce = ""
    @State private var email = ""
    @State private var name = ""

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                Text("CityRace")
                    .font(.largeTitle.bold())
                Text("Race the city. Learn its stories.")
                    .foregroundStyle(.secondary)

                SignInWithAppleButton(.signIn) { request in
                    nonce = UUID().uuidString + UUID().uuidString
                    request.requestedScopes = [.fullName, .email]
                    request.nonce = sha256Hex(Array(nonce.utf8))
                } onCompletion: { result in
                    finish(result)
                }
                .signInWithAppleButtonStyle(.black)
                .frame(height: 50)
                .disabled(model.state.busy)

                if AppConfig.devSignInEnabled {
                    devSignIn
                }
                if model.state.busy {
                    ProgressView()
                }
                ErrorLine(state: model.state)
            }
            .padding(24)
        }
    }

    private var devSignIn: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Development server")
                .font(.headline)
            TextField("Email", text: $email)
                .textContentType(.emailAddress)
                .keyboardType(.emailAddress)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            TextField("Display name (optional)", text: $name)
            Button("Sign in without Apple") {
                Task { await model.signInDev(email: email, displayName: name) }
            }
            .buttonStyle(.bordered)
            .disabled(model.state.busy || !email.contains("@"))
        }
        .textFieldStyle(.roundedBorder)
        .padding(.top, 24)
    }

    private func finish(_ result: Result<ASAuthorization, any Error>) {
        switch result {
        case .success(let authorization):
            guard let credential = authorization.credential as? ASAuthorizationAppleIDCredential,
                let data = credential.identityToken,
                let token = String(data: data, encoding: .utf8)
            else {
                model.report("Apple did not finish signing you in. Try again.")
                return
            }
            // Apple only gives the name the first time this Apple ID signs in.
            let fullName = credential.fullName.map { PersonNameComponentsFormatter().string(from: $0) }
            let sentNonce = nonce
            Task {
                await model.signInWithApple(
                    identityToken: token, nonce: sentNonce, fullName: (fullName?.isEmpty ?? true) ? nil : fullName
                )
            }
        case .failure(let error):
            // Closing the sheet is not a problem worth reporting.
            if (error as? ASAuthorizationError)?.code != .canceled {
                model.report("Apple did not finish signing you in. Try again.")
            }
        }
    }
}
