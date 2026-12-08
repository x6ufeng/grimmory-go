import {Component, inject, OnInit, signal} from '@angular/core';
import {AuthService} from '../../service/auth.service';
import {ActivatedRoute, Router} from '@angular/router';
import {FormsModule} from '@angular/forms';
import {Password} from '@openng/optimus-ui/password';
import {Button} from '@openng/optimus-ui/button';
import {Message} from '@openng/optimus-ui/message';
import {InputText} from '@openng/optimus-ui/inputtext';
import {take} from 'rxjs/operators';
import {TranslocoDirective, TranslocoService} from '@jsverse/transloco';

@Component({
  selector: 'app-login',
  imports: [
    FormsModule,
    Password,
    Button,
    Message,
    InputText,
    TranslocoDirective
  ],
  templateUrl: './login.component.html',
  styleUrls: ['./login.component.scss']
})
export class LoginComponent implements OnInit {
  private readonly authService = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly translocoService = inject(TranslocoService);
  username = '';
  password = '';
  errorMessage = '';
  infoMessage = '';
  readonly isLoginInProgress = signal(false);

  ngOnInit(): void {
    this.authService.clearSessionOnLoginPage();

    this.route.queryParams.pipe(take(1)).subscribe(params => {
      if (params['reason'] === 'session_revoked') {
        this.infoMessage = this.translocoService.translate('auth.login.sessionRevoked');
      }
    });
  }

  login(): void {
    // A slow response invites a second click; ignore it so we do not create
    // a second refresh token (and invalidate the first one) for one login attempt.
    if (this.isLoginInProgress()) {
      return;
    }
    this.isLoginInProgress.set(true);
    this.errorMessage = '';

    this.authService.internalLogin({username: this.username, password: this.password}).subscribe({
      next: (response) => {
        if (response.isDefaultPassword) {
          this.router.navigate(['/change-password']);
        } else {
          this.router.navigate(['/dashboard']);
        }
      },
      error: (error) => {
        if (error.status === 0) {
          this.errorMessage = this.translocoService.translate('auth.login.connectionError');
        } else if (error.status === 429) {
          this.errorMessage = this.translocoService.translate('auth.login.rateLimited');
        } else {
          this.errorMessage = error?.error?.message || this.translocoService.translate('auth.login.unexpectedError');
        }
      }
    }).add(() => {
      this.isLoginInProgress.set(false);
    });
  }

}
